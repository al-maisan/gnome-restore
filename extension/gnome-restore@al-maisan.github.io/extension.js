// SPDX-License-Identifier: GPL-2.0-or-later
//
// D-Bus bridge for the gnome-restore daemon. On Wayland only code running
// inside gnome-shell can see and move other apps' windows, so this extension
// exposes exactly two calls; all logic lives in the daemon.

import Gio from 'gi://Gio';
import GLib from 'gi://GLib';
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
const MAX_GEOMETRY = 4096;
// Meta.Window ids are 64-bit integers.
const ID_RE = /^[0-9]{1,20}$/;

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
    if (json.length > MAX_GEOMETRY)
        throw new Error('geometry too large');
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
// sends windows to reachable workspaces in that mode. With fixed workspaces
// mutter would save an appended workspace in the num-workspaces setting for
// good, so the window goes to the last one instead.
function moveToWorkspace(win, index) {
    const manager = global.workspace_manager;
    if (!Meta.prefs_get_dynamic_workspaces())
        index = Math.min(index, manager.n_workspaces - 1);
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

function list() {
    return JSON.stringify({
        dynamic_workspaces: Meta.prefs_get_dynamic_workspaces(),
        windows: trackedWindows().map(describe),
    });
}

function placeById(id, json) {
    if (!ID_RE.test(id))
        throw new Error('invalid id');
    const g = parseGeometry(json);
    const win = trackedWindows().find(w => String(w.get_id()) === id);
    if (!win)
        throw new Error('no such window');
    place(win, g);
}

function fail(invocation, e) {
    if (e instanceof GLib.Error)
        invocation.return_gerror(e);
    else
        invocation.return_dbus_error(`org.gnome.gjs.JSError.${e.name}`, e.message);
}

// Calls back with the error of a stat of <path>, or null; in a thread, so a
// slow file system cannot stall gnome-shell.
function stat(path, cb) {
    Gio.File.new_for_path(path).query_info_async('standard::type',
        Gio.FileQueryInfoFlags.NONE, GLib.PRIORITY_DEFAULT, null, (file, res) => {
            try {
                file.query_info_finish(res);
                cb(null);
            } catch (e) {
                cb(e);
            }
        });
}

// Replies to <invocation> with the result of <handler> (as <type>, if any),
// but only for callers outside a Flatpak sandbox: xdg-dbus-proxy lets an app
// that may talk to any gnome-shell name reach this object too, as it shares
// gnome-shell's connection. The test is xdg-desktop-portal's: a
// /.flatpak-info in the caller's root (Flatpak puts one in the proxy's
// sandbox as well). Anything unclear, such as a caller that is gone, is
// refused.
function serve(invocation, type, handler) {
    const run = () => {
        try {
            const out = handler();
            invocation.return_value(type ? new GLib.Variant(type, [out]) : null);
        } catch (e) {
            fail(invocation, e);
        }
    };
    const deny = () => invocation.return_dbus_error(
        'org.freedesktop.DBus.Error.AccessDenied', 'sandboxed callers are not allowed');
    invocation.get_connection().call(
        'org.freedesktop.DBus', '/org/freedesktop/DBus', 'org.freedesktop.DBus',
        'GetConnectionUnixProcessID', new GLib.Variant('(s)', [invocation.get_sender()]),
        new GLib.VariantType('(u)'), Gio.DBusCallFlags.NONE, -1, null, (conn, res) => {
            let pid;
            try {
                [pid] = conn.call_finish(res).deepUnpack();
            } catch (e) {
                fail(invocation, e);
                return;
            }
            const root = `/proc/${pid}/root`;
            stat(`${root}/.flatpak-info`, err => {
                if (!err?.matches(Gio.IOErrorEnum, Gio.IOErrorEnum.NOT_FOUND))
                    deny();
                else // also "not found" once the caller is gone
                    stat(root, err2 => (err2 ? deny() : run()));
            });
        });
}

export default class GnomeRestoreExtension extends Extension {
    enable() {
        // a call checked after disable() must not act any more
        const enabled = f => () => {
            if (!this._dbus)
                throw new Error('extension disabled');
            return f();
        };
        this._dbus = Gio.DBusExportedObject.wrapJSObject(IFACE_XML, {
            ListAsync: (_params, invocation) => serve(invocation, '(s)', enabled(list)),
            PlaceAsync: ([id, json], invocation) =>
                serve(invocation, null, enabled(() => placeById(id, json))),
        });
        this._dbus.export(Gio.DBus.session, OBJECT_PATH);
        let warned = false;
        this._ownerId = Gio.bus_own_name_on_connection(
            Gio.DBus.session, BUS_NAME, Gio.BusNameOwnerFlags.NONE, null,
            () => {
                if (!warned)
                    console.warn(`gnome-restore: ${BUS_NAME} is owned by another process`);
                warned = true;
            });
    }

    disable() {
        Gio.bus_unown_name(this._ownerId);
        this._ownerId = 0;
        this._dbus.unexport();
        this._dbus = null;
    }
}
