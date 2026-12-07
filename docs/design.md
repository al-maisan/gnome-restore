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
(titles change constantly). Nothing is saved on exit or while `List` fails
(lock screen, shell going down).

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
to 3 times. The restore phase ends when all slots are filled or after 2 min;
tracking starts only then, so a half-restored state is never saved.

gnome-terminal does not reopen its windows, so the daemon starts it with one
`--window` per missing terminal window.

## 5. Security

- State file `$XDG_STATE_HOME/gnome-restore/state.json`: mode 0600, written
  atomically (temp file + rename). Window titles are private data and are not
  logged.
- The extension caps workspace index (35), monitor, coordinates and sizes so a
  bad caller cannot create thousands of workspaces.
- Any process of the user on the session bus can call `List`/`Place`; that is
  the trust level of the session itself.
