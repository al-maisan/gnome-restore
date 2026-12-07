# gnome-restore — design

This document explains *why* things are the way they are; the
[README](../README.md) explains how to use them.

## 1. Goal

After login, every window is back on its workspace, monitor, position and
size — including several windows of the same app.

Non-goals: starting apps (GNOME autostart does that; browsers reopen their
own windows), restoring tabs or terminal working directories.

## 2. Why a daemon plus an extension

On Wayland only code inside gnome-shell can see or move other apps' windows
(`org.gnome.Shell.Eval` is disabled). The extension is therefore a thin D-Bus
bridge with two calls — `List` and `Place` — and validates every input. All
logic lives in the Go daemon, where it can be unit-tested.

Why not Smart Auto Move NG: it keeps one saved slot per app; extra windows of
the same app are never saved (upstream issue #159, won't fix).

## 3. Saving: the settle rule

At logout apps quit one by one before the daemon is stopped. Saving then
would replace the layout with an empty or partial one. The daemon therefore
saves only once the *set* of windows has been unchanged for 20 s. Moves of
existing windows are saved at once; title-only changes at most once a minute
(titles change constantly). Nothing is saved on exit, while `List` fails
(lock screen, shell going down), or when no window is open.

The settle rule alone is not enough if logout takes longer than 20 s. So the
daemon also listens for gnome-session's `SessionOver` signal and stops saving
for good when it arrives. gnome-session (checked in 51.0) emits it when the
end-session phase starts, before apps are stopped; it needs no reply, so a
stuck daemon cannot delay a logout (unlike registering as a session client).
Only the owner of `org.gnome.SessionManager` is listened to.

Cost: a window opened less than 20 s before logout is not remembered.

## 4. Restoring: once per login

The state file records the session (boot id + gnome-shell PID) it belongs to.
A restore runs only when that differs from the current one, so a daemon
restart never moves windows the user has since arranged.

Matching a new window to a saved one (same `wm_class`):

1. title similarity ≥ 0.8 (normalized Levenshtein), best pairs first;
2. otherwise, after 15 s (browsers change titles while loading), the
   earliest-created remaining slot — window creation order is the most stable
   signal left.

Wayland clients may ignore a move, so each placement is checked and resent up
to 3 times.

With dynamic workspaces gnome-shell removes empty workspaces in between, so a
window sent to workspace 3 while 2 is empty lands lower. In that mode
(`List` reports it) a window is only sent to a workspace at most one above the
highest occupied one, lowest workspace first; the others wait. When the
restore time is up, the waiting windows are placed lowest first, so the
workspaces at least keep their order.

The restore phase ends when all slots are filled or after 2 min; tracking
starts only then, so a half-restored state is never saved.

gnome-terminal does not reopen its windows, so the daemon starts it with one
`--window` per missing terminal window, at most 16: any app can claim the
`org.gnome.Terminal` wm_class and get hundreds of windows saved.

## 5. Leaving apps out

The exclude list is a text file of `wm_class` names
(`$XDG_CONFIG_HOME/gnome-restore/exclude`), edited by hand or with
`gnome-restore exclude/include`. The daemon checks the file's mtime and
size on every poll and re-reads it when they change, so no restart or
signal is needed. Excluded windows are removed before both the restorer
and the tracker see them: they are never placed, never saved, and their
opening or closing does not reset the settle timer. A list that cannot be
parsed is reported once and the last good list stays in use; the commands
refuse to rewrite such a file.

## 6. Security

- State file `$XDG_STATE_HOME/gnome-restore/state.json`: mode 0600, written
  atomically (temp file + rename). Window titles are private data and are not
  logged.
- The extension caps workspace index (35), monitor, coordinates and sizes so a
  bad caller cannot create thousands of workspaces. `Place` refuses geometry
  over 4096 bytes and window ids that are not short digit strings before
  parsing anything.
- With fixed workspaces the extension never adds a workspace: mutter would
  save the higher count in `num-workspaces` for good. A window for a
  workspace past the last one goes to the last one.
- Any process of the user on the session bus can call `List`/`Place`; that is
  the trust level of the session itself. Flatpak apps are refused: the
  extension shares gnome-shell's bus connection, and xdg-dbus-proxy lets an
  app that may talk to *any* gnome-shell name reach it. The extension asks
  the bus for the caller's PID and, like xdg-desktop-portal, treats it as
  sandboxed if `/proc/<pid>/root/.flatpak-info` exists (Flatpak's D-Bus proxy
  has one too). A caller it cannot check, e.g. one that has exited, is
  refused as well. All of this is asynchronous, so it never blocks the shell.
- The extension logs a warning if another process holds its bus name.
- The daemon and the commands never call the extension's well-known bus
  name: any process of the user can take it, e.g. while the screen is locked
  and the extension is off. They call the extension's object on gnome-shell's
  own connection, and wait for the extension until that connection exports
  its interface.
- gnome-shell claims `org.gnome.Shell` with `ALLOW_REPLACEMENT` (checked in
  51.1), so any process of the user can take that name too. The owner is
  therefore trusted only if `/proc/PID/exe` of its process is a file named
  `gnome-shell` that only root can have changed: a regular file, and it and
  every directory up to `/` owned by root and not writable by group or
  others, no symlinks. The link shows the path in the process's own mount
  namespace, where anything may be bind-mounted, so the inode actually
  running (`stat` of `/proc/PID/exe`) must also be the file at that path
  (same device and inode). After an upgrade the link reads
  "`gnome-shell (deleted)`": the file now at that path is checked as above,
  and the running inode must be an unlinked regular file owned by root and
  not writable by group or others. A gnome-shell built and run from the
  user's home is not trusted (accepted cost). The trusted owner's unique
  name is then pinned for the client's life. A later new owner is warned
  about once and ignored; unique names are never reused, so once
  gnome-shell is gone calls just fail (a new gnome-shell means a new login,
  and systemd restarts the daemon with it).
- Limit: processes running as the user are trusted beyond the checks
  above. Where `kernel.yama.ptrace_scope` is 0 (Fedora sets it so; the
  kernel and Ubuntu default to 1) they can ptrace gnome-shell itself, and a
  local install (`~/.local`) leaves the binary, the unit and the extension
  writable by the user. The checks keep sandboxed apps out and stop a
  same-user process from simply posing as the extension or gnome-shell;
  they do not make a hostile same-user process harmless. One corner is
  left open on purpose: an impostor that runs a root-owned interpreter
  bind-mounted over `/usr/bin/gnome-shell` passes the "(deleted)" rule
  once an upgrade of that interpreter's own package unlinks it.
- `wm_class` is set by the app (on Wayland, any valid UTF-8), so the commands
  print names with unprintable characters (or that the exclude list would
  refuse) Go-quoted (`%q`): no terminal escapes get through.
