#!/usr/bin/env bash
# End-to-end tests against a real, headless gnome-shell: make e2e
# Runs everything on a private session bus with a throwaway HOME and
# in-memory settings, so the desktop it runs on is not touched. Only
# processes started here are stopped. Needs gnome-shell, gnome-text-editor,
# gnome-calculator, gdbus, gnome-extensions, python3 with PyGObject and
# bin/gnome-restore (make build).
set -uo pipefail # no -e: the checks must go on after a failure
self=$(realpath "$0")
cd "$(dirname "$self")/.." || exit 1

if [[ -z ${GR_E2E_INNER:-} ]]; then
	[[ -x bin/gnome-restore ]] || { echo "e2e: run 'make build' first" >&2; exit 1; }
	# Containers have no runtime dir; the bus services need it too.
	if [[ -z ${XDG_RUNTIME_DIR:-} ]]; then
		XDG_RUNTIME_DIR=$(mktemp -d)
		export XDG_RUNTIME_DIR GR_E2E_RUNDIR=$XDG_RUNTIME_DIR
	fi
	# the private bus and the apps log a lot: keep it out of the results
	log=${TMPDIR:-/tmp}/gnome-restore-e2e.log
	echo "e2e: logs in $log"
	exec env GR_E2E_INNER=1 dbus-run-session -- "$self" "$@" 2>"$log"
fi

src=$PWD
uuid=gnome-restore@al-maisan.github.io
tmp=$(mktemp -d)
export HOME=$tmp/home XDG_DATA_HOME=$tmp/home/.local/share XDG_CONFIG_HOME=$tmp/home/.config \
	XDG_STATE_HOME=$tmp/home/.local/state XDG_CACHE_HOME=$tmp/home/.cache GSETTINGS_BACKEND=memory
unset DISPLAY WAYLAND_DISPLAY
# gnome-shell does not start without a system bus, which containers lack:
# a throwaway one does (the system services it asks for are just missing).
sysbus_pid=
if [[ -z ${DBUS_SYSTEM_BUS_ADDRESS:-} && ! -S /run/dbus/system_bus_socket ]]; then
	export DBUS_SYSTEM_BUS_ADDRESS=unix:path=$tmp/system_bus
	sysbus_pid=$(dbus-daemon --session --fork --print-pid --address="$DBUS_SYSTEM_BUS_ADDRESS")
fi
mkdir -p "$XDG_DATA_HOME/gnome-shell/extensions"
cp -r "extension/$uuid" "$XDG_DATA_HOME/gnome-shell/extensions/"
state=$XDG_STATE_HOME/gnome-restore/state.json
display=gnome-restore-e2e-$$
D=(--session --dest io.github.almaisan.GnomeRestore --object-path /io/github/almaisan/GnomeRestore --method)
M=io.github.almaisan.GnomeRestore
pids=() shell_pid=
fail=0

# shellcheck disable=SC2329 # run by the EXIT trap
cleanup() {
	stop_all
	if [[ -n $sysbus_pid ]]; then kill "$sysbus_pid" 2>/dev/null; fi
	rm -rf "$tmp" "${GR_E2E_RUNDIR:-}"
}
trap cleanup EXIT

check() { # check <name> <want> <got>
	if [[ $2 == "$3" ]]; then echo "ok   - $1"; else echo "FAIL - $1: want '$2', got '$3'"; fail=1; fi
}

snap() { gdbus call "${D[@]}" $M.List | sed "s/^('//; s/',)$//"; }
# Prints "<class> <workspace> <x>" per window, sorted.
layout() {
	snap | python3 -I -c '
import json, sys
for w in sorted(json.load(sys.stdin)["windows"], key=lambda w: (w["wm_class"], w["workspace"])):
    print(w["wm_class"].split(".")[-1], w["workspace"], w["x"])' | paste -sd,
}
# Prints the ids of windows whose class contains <word>, oldest first.
ids() {
	snap | python3 -I -c '
import json, sys
ws = sorted(json.load(sys.stdin)["windows"], key=lambda w: w["seq"])
print(" ".join(w["id"] for w in ws if sys.argv[1] in w["wm_class"]))' "$1"
}
# Prints "<workspace> <x>" of window <id>.
where() {
	snap | python3 -I -c '
import json, sys
for w in json.load(sys.stdin)["windows"]:
    if w["id"] == sys.argv[1]:
        print(w["workspace"], w["x"])' "$1"
}
# Moves window <id> to <workspace> and <x>, again until the app takes it:
# a new window may ignore the first move, as the daemon knows.
place() { # place <id> <workspace> <x>
	local _
	for _ in 1 2 3 4 5; do
		gdbus call "${D[@]}" $M.Place "$1" "$(printf '{"workspace":%d,"monitor":0,"x":%d,"y":100,"width":600,"height":500,"maximized":false,"fullscreen":false,"above":false,"sticky":false}' "$2" "$3")" >/dev/null
		sleep 0.5
		[[ $(where "$1") == "$2 $3" ]] && return 0
	done
	return 1
}
run() { WAYLAND_DISPLAY=$display GDK_BACKEND=wayland "$@" >/dev/null 2>&1 & pids+=($!); }
daemon() { "$src/bin/gnome-restore" -debug >>"$tmp/daemon.log" 2>&1 & pids+=($!); }
wait_for() { # wait_for <seconds> <command...>: until the command succeeds
	local n=$(($1 * 2))
	shift
	while ((n-- > 0)); do "$@" >/dev/null 2>&1 && return 0; sleep 0.5; done
	return 1
}
# shellcheck disable=SC2329 # run by wait_for
# True if <n> windows are open and drawn (moves sent before that are lost).
windows() { [[ $(snap | python3 -I -c 'import json, sys; print(sum(w["width"] > 50 and w["height"] > 50 for w in json.load(sys.stdin)["windows"]))') == "$1" ]]; }

start_shell() {
	gnome-shell --headless --wayland --virtual-monitor 1920x1080 --wayland-display "$display" >>"$tmp/shell.log" 2>&1 &
	shell_pid=$!
	wait_for 30 gdbus introspect --session --dest org.gnome.Shell --object-path /org/gnome/Shell || { echo "FAIL - gnome-shell did not start"; tail -20 "$tmp/shell.log"; exit 1; }
}
login() {
	start_shell
	gnome-extensions enable "$uuid"
	wait_for 10 snap || { echo "FAIL - extension not on the bus"; tail -20 "$tmp/shell.log"; exit 1; }
}
stop_all() {
	if ((${#pids[@]})); then kill "${pids[@]}" 2>/dev/null; fi
	pids=()
	if [[ -n $shell_pid ]]; then
		kill "$shell_pid" 2>/dev/null
		wait "$shell_pid" 2>/dev/null
		shell_pid=
	fi
	sleep 1
}
# shellcheck disable=SC2329 # run by wait_for
saved() { [[ -f $state ]] && grep -q '"windows":\[{' "$state"; }

echo "# gnome-shell $(gnome-shell --version | awk '{ print $3 }')"

echo "# extension API"
login
run gnome-text-editor
wait_for 20 windows 1
id=$(ids TextEditor)
place "$id" 1 200
check "Place moves the window" "TextEditor 1 200" "$(layout)"
check "Place rejects bad input" yes "$(gdbus call "${D[@]}" $M.Place "$id" '{"workspace":999}' >/dev/null 2>&1 && echo no || echo yes)"
geo='{"workspace":0,"monitor":0,"x":1,"y":1,"width":10,"height":10,"maximized":false,"fullscreen":false,"above":false,"sticky":false}'
rejected() { gdbus call "${D[@]}" $M.Place "$@" >/dev/null 2>&1 && echo no || echo yes; }
check "Place rejects unknown windows" yes "$(rejected 999999 "$geo")"
check "Place rejects bad ids" yes "$(rejected "$id " "$geo")"
check "Place rejects geometry over 4096 bytes" yes "$(rejected "$id" "$geo$(printf '%5000s' '')")"
# A stand-in Flatpak app: /.flatpak-info in its root, as Flatpak gives the app
# and its D-Bus proxy. Needs bwrap and user namespaces (not in CI containers).
sandboxed() { # sandboxed <info file> <command...>
	local info=$1 bus=${DBUS_SESSION_BUS_ADDRESS#unix:path=}
	shift
	bus=${bus%%,*}
	bwrap --ro-bind /usr /usr --symlink usr/lib64 /lib64 --symlink usr/lib /lib --symlink usr/bin /bin \
		--proc /proc --dev /dev --bind "$bus" "$bus" ${info:+--ro-bind "$info" /.flatpak-info} -- "$@"
}
printf '[Application]\nname=org.example.App\n' >"$tmp/flatpak-info"
if command -v bwrap >/dev/null && sandboxed "" gdbus call "${D[@]}" $M.List >/dev/null 2>&1; then
	refused() { [[ $(sandboxed "$tmp/flatpak-info" gdbus call "${D[@]}" "$@" 2>&1) == *AccessDenied* ]] && echo yes || echo no; }
	check "List refuses Flatpak callers" yes "$(refused $M.List)"
	check "Place refuses Flatpak callers" yes "$(refused $M.Place "$id" "$geo")"
else
	echo "skip - Flatpak callers: bwrap missing or not usable"
fi
stop_all

echo "# fixed workspaces"
# keyfile settings, so gnome-shell starts with fixed workspaces and the test
# sees what mutter writes back
mkdir -p "$XDG_CONFIG_HOME/glib-2.0/settings"
printf '[org/gnome/mutter]\ndynamic-workspaces=false\n[org/gnome/desktop/wm/preferences]\nnum-workspaces=2\n' \
	>"$XDG_CONFIG_HOME/glib-2.0/settings/keyfile"
GSETTINGS_BACKEND=keyfile login
run gnome-text-editor
wait_for 20 windows 1
id=$(ids TextEditor)
check "List reports fixed workspaces" False "$(snap | python3 -I -c 'import json, sys; print(json.load(sys.stdin)["dynamic_workspaces"])')"
place "$id" 1 200 # wait until the window takes moves
gdbus call "${D[@]}" $M.Place "$id" "${geo/\"workspace\":0/\"workspace\":3}" >/dev/null
sleep 1
check "a workspace past the last one goes to the last" "1" "$(where "$id" | cut -d' ' -f1)"
check "num-workspaces unchanged" "num-workspaces=2" "$(grep num-workspaces "$XDG_CONFIG_HOME/glib-2.0/settings/keyfile")"
stop_all
rm -rf "$XDG_CONFIG_HOME/glib-2.0"

echo "# bus name taken"
start_shell
python3 -I -W ignore -c '
from gi.repository import Gio, GLib
Gio.bus_own_name_on_connection(Gio.bus_get_sync(Gio.BusType.SESSION), "io.github.almaisan.GnomeRestore", Gio.BusNameOwnerFlags.NONE, None, None)
GLib.MainLoop().run()' &
pids+=($!)
wait_for 10 gdbus call --session --dest org.freedesktop.DBus --object-path /org/freedesktop/DBus --method org.freedesktop.DBus.GetNameOwner $M
gnome-extensions enable "$uuid"
wait_for 10 grep -q 'owned by another process' "$tmp/shell.log" || true
check "a taken bus name is logged" 1 "$(grep -c 'owned by another process' "$tmp/shell.log")"
stop_all

echo "# save, log in again, restore (windows out of order)"
rm -rf "$XDG_STATE_HOME"
login
run gnome-text-editor
wait_for 20 windows 1
run gnome-text-editor --new-window
wait_for 20 windows 2
run gnome-calculator
wait_for 20 windows 3
read -r e1 e2 <<<"$(ids TextEditor)"
place "$e1" 0 100
place "$e2" 1 300
place "$(ids Calculator)" 2 500
want=$(layout)
check "layout before logout" "Calculator 2 500,TextEditor 0 100,TextEditor 1 300" "$want"
daemon
wait_for 40 saved || true
check "layout saved" yes "$(saved && echo yes || echo no)"
stop_all

login
# the calculator's workspace (2) is not reachable until the editors are back
run gnome-calculator
wait_for 20 windows 1
dynamic=$(snap | python3 -I -c 'import json, sys; print(json.load(sys.stdin)["dynamic_workspaces"])')
echo "# dynamic workspaces: $dynamic"
daemon
sleep 3
if [[ $dynamic == True ]]; then
	check "window for an unreachable workspace waits" "Calculator 0" "$(layout | cut -d' ' -f1-2)"
else
	check "fixed workspaces: window placed at once" "Calculator 2" "$(layout | cut -d' ' -f1-2)"
fi
run gnome-text-editor
wait_for 20 windows 2
run gnome-text-editor --new-window
wait_for 20 windows 3
# two editors with the same title: matched by creation order after 15 s
# shellcheck disable=SC2329 # run by wait_for
restored() { [[ $(layout) == "$want" ]]; }
wait_for 30 restored || true
check "all windows restored" "$want" "$(layout)"
stop_all

echo "# SessionOver"
# A stand-in gnome-session owns the name and emits SessionOver on SIGUSR1.
# It joins the bus after the daemon starts: the daemon must follow it.
rm -rf "$XDG_STATE_HOME"
login
run gnome-calculator
wait_for 20 windows 1
: >"$tmp/daemon.log"
daemon
sleep 2
python3 -I -W ignore -c '
import signal
from gi.repository import Gio, GLib
bus = Gio.bus_get_sync(Gio.BusType.SESSION)
Gio.bus_own_name_on_connection(bus, "org.gnome.SessionManager", Gio.BusNameOwnerFlags.NONE, None, None)
def over():
    bus.emit_signal(None, "/org/gnome/SessionManager", "org.gnome.SessionManager", "SessionOver", None)
    return GLib.SOURCE_REMOVE
GLib.unix_signal_add(GLib.PRIORITY_DEFAULT, signal.SIGUSR1, over)
GLib.MainLoop().run()' &
sm=$!
pids+=("$sm")
wait_for 10 gdbus call --session --dest org.freedesktop.DBus --object-path /org/freedesktop/DBus --method org.freedesktop.DBus.GetNameOwner org.gnome.SessionManager
gdbus emit --session --object-path /org/gnome/SessionManager --signal org.gnome.SessionManager.SessionOver
wait_for 40 saved || true
check "SessionOver from another process is ignored" yes "$(saved && echo yes || echo no)"
rm -f "$state"
kill -USR1 "$sm"
wait_for 10 grep -q 'session ending' "$tmp/daemon.log" || true
run gnome-calculator
sleep 25
check "SessionOver from gnome-session (joined later) stops saving" "1 no" "$(grep -c 'session ending' "$tmp/daemon.log") $([[ -e $state ]] && echo yes || echo no)"

stop_all

echo "# exclude"
rm -rf "$XDG_STATE_HOME" "$XDG_CONFIG_HOME/gnome-restore"
login
run gnome-text-editor
wait_for 20 windows 1
run gnome-calculator
wait_for 20 windows 2
daemon
# excluded while the daemon runs: it must pick the list up by itself
"$src/bin/gnome-restore" exclude org.gnome.Calculator >/dev/null
check "windows marks the excluded app" "org.gnome.Calculator 1 excluded" \
	"$("$src/bin/gnome-restore" windows | awk '$1 == "org.gnome.Calculator" { print $1, $2, $3 }')"
wait_for 40 saved || true
saved_classes() {
	python3 -I -c 'import json, sys; print(" ".join(sorted(w["wm_class"] for w in json.load(open(sys.argv[1]))["windows"])))' "$state"
}
check "excluded app not saved" "org.gnome.TextEditor" "$(saved_classes 2>/dev/null)"

exit "$fail"
