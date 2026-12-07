// SPDX-License-Identifier: GPL-2.0-or-later
//
// D-Bus bridge for the gnome-restore daemon. On Wayland only code running
// inside gnome-shell can see and move other apps' windows, so this extension
// exposes exactly two calls; all logic lives in the daemon.

import Gio from 'gi://Gio';
import Meta from 'gi://Meta';
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';

const BUS_NAME = 'io.github.almaisan.GnomeRestore';
const OBJECT_PATH = '/io/github/almaisan/GnomeRestore';
const IFACE_XML = `
<node>
  <interface name="${BUS_NAME}">
    <method name="List">
      <arg type="s" direction="out" name="snapshot"/>
    </method>
    <method name="Place">
      <arg type="s" direction="in" name="id"/>
      <arg type="s" direction="in" name="geometry"/>
    </method>
  </interface>
</node>`;

// Upper bounds for caller-supplied values; stop a bad call from creating
// thousands of workspaces or absurd window sizes.
const MAX_WORKSPACE = 35;
const MAX_COORD = 100000;

function isTracked(win) {
    return (
        win.get_window_type() === Meta.WindowType.NORMAL &&
        !win.is_skip_taskbar() &&
        win.get_workspace() !== null
    );
}

function trackedWindows() {
    return global
        .get_window_actors()
        .map(actor => actor.get_meta_window())
        .filter(win => win !== null && isTracked(win));
}

function describe(win) {
    const rect = win.get_frame_rect();
    return {
        id: String(win.get_id()),
        wm_class: win.get_wm_class() ?? '',
        title: win.get_title() ?? '',
        seq: win.get_stable_sequence(),
        workspace: win.get_workspace().index(),
        monitor: win.get_monitor(),
        x: rect.x,
        y: rect.y,
        width: rect.width,
        height: rect.height,
        maximized: win.is_maximized(),
        fullscreen: win.is_fullscreen(),
        above: win.is_above(),
        sticky: win.is_on_all_workspaces(),
    };
}

function intIn(obj, key, min, max) {
    const v = obj[key];
    if (!Number.isInteger(v) || v < min || v > max)
        throw new Error(`invalid ${key}`);
    return v;
}

function bool(obj, key) {
    const v = obj[key];
    if (typeof v !== 'boolean')
        throw new Error(`invalid ${key}`);
    return v;
}

function parseGeometry(json) {
    const g = JSON.parse(json);
    if (g === null || typeof g !== 'object')
        throw new Error('geometry must be an object');
    return {
        workspace: intIn(g, 'workspace', 0, MAX_WORKSPACE),
        monitor: intIn(g, 'monitor', 0, 64),
        x: intIn(g, 'x', -MAX_COORD, MAX_COORD),
        y: intIn(g, 'y', -MAX_COORD, MAX_COORD),
        width: intIn(g, 'width', 1, MAX_COORD),
        height: intIn(g, 'height', 1, MAX_COORD),
        maximized: bool(g, 'maximized'),
        fullscreen: bool(g, 'fullscreen'),
        above: bool(g, 'above'),
        sticky: bool(g, 'sticky'),
    };
}

// With dynamic workspaces gnome-shell also removes empty workspaces in
// between, so a window sent past an empty one lands lower; the daemon only
// sends windows to reachable workspaces in that mode.
function moveToWorkspace(win, index) {
    const manager = global.workspace_manager;
    // missing workspaces are only kept if a window is on them
    for (let i = manager.n_workspaces; i <= index; i++) {
        win.change_workspace_by_index(i - 1, false);
        manager.append_new_workspace(false, 0);
    }
    win.change_workspace_by_index(index, false);
}

function place(win, g) {
    // clear states first: mutter can resend the current geometry when leaving
    // fullscreen/maximized and overwrite a pending Wayland move
    if (!g.fullscreen && win.is_fullscreen())
        win.unmake_fullscreen();
    if (!g.maximized && win.is_maximized())
        win.unmaximize();

    if (g.monitor < global.display.get_n_monitors())
        win.move_to_monitor(g.monitor);

    if (g.sticky) {
        win.stick();
    } else {
        win.unstick();
        moveToWorkspace(win, g.workspace);
    }

    // repeated on purpose: some clients (Firefox) ignore the first request
    for (let i = 0; i < 2; i++) {
        win.move_resize_frame(false, g.x, g.y, g.width, g.height);
        if (g.maximized)
            win.maximize();
    }

    if (g.fullscreen && !win.is_fullscreen())
        win.make_fullscreen();
    if (g.above)
        win.make_above();
    else
        win.unmake_above();
}

export default class GnomeRestoreExtension extends Extension {
    enable() {
        this._dbus = Gio.DBusExportedObject.wrapJSObject(IFACE_XML, {
            List: () => JSON.stringify({
                dynamic_workspaces: Meta.prefs_get_dynamic_workspaces(),
                windows: trackedWindows().map(describe),
            }),
            Place: (id, json) => {
                const g = parseGeometry(json);
                const win = trackedWindows().find(w => String(w.get_id()) === id);
                if (!win)
                    throw new Error('no such window');
                place(win, g);
            },
        });
        this._dbus.export(Gio.DBus.session, OBJECT_PATH);
        this._ownerId = Gio.bus_own_name_on_connection(
            Gio.DBus.session, BUS_NAME, Gio.BusNameOwnerFlags.NONE, null, null);
    }

    disable() {
        Gio.bus_unown_name(this._ownerId);
        this._ownerId = 0;
        this._dbus.unexport();
        this._dbus = null;
    }
}
