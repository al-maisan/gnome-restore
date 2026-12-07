# gnome-restore

Puts your windows back after you log in to GNOME: same workspace, monitor,
position, size, maximized/fullscreen/always-on-top/sticky state — for every
window, including several windows of the same app.

GNOME (Wayland) has no working session restore today, and on Wayland no
normal program can see or move other apps' windows. gnome-restore is two parts:

- `gnome-restore` — a Go daemon (systemd user service) with all the logic.
- `gnome-restore@al-maisan.github.io` — a tiny GNOME Shell extension that only
  lists windows and moves them, over D-Bus
  (`io.github.almaisan.GnomeRestore`, methods `List` and `Place`).

## How it works

**Saving.** Every 2 s the daemon lists the windows. The layout is written to
`$XDG_STATE_HOME/gnome-restore/state.json` (mode 0600) only after the set of
windows has been unchanged for 20 s. At logout apps close one by one before
the daemon stops; this rule keeps that half-closed state from replacing the
layout. Moves of existing windows are saved right away, title-only changes at
most once a minute. Nothing is saved while the extension is unavailable (lock
screen), when no window is open, or once gnome-session signals that the
session is ending.

**Restoring.** Once per login (boot id + gnome-shell PID), for up to 2 min:

1. Apps that do not reopen their own windows are started:
   `gnome-terminal --window …`, one per missing terminal window.
2. Each new window is paired with a saved window of the same app (`wm_class`):
   first by title (≥ 80 % similar), else — after 15 s, since browsers change
   titles while loading — by creation order.
3. The window is moved, checked, and moved again (up to 3 tries) if the app
   ignored the request.

Apps themselves are not started (except terminals). Use GNOME autostart and
each app's own "continue where you left off" setting for that.

## Limits

- gnome-terminal working directories and tabs are not restored; terminals open in `$HOME`.
- Matching is a best guess when several windows of one app have similar titles.
- With dynamic workspaces, if an app that had windows on a lower workspace
  does not start, windows above it move down to close the gap (GNOME does not
  keep empty workspaces in between).
- A window opened less than 20 s before logout is not remembered.
- Any process of your user on the session bus can call `List` (window titles)
  and `Place`. That is the same trust level as the rest of your session.

Design notes: [docs/design.md](docs/design.md).

## Install

Requires Go ≥ 1.26 and GNOME Shell 51.

```sh
make install PREFIX=$HOME/.local USERUNITDIR=$HOME/.config/systemd/user
```

Then log out and back in (GNOME on Wayland only discovers new extensions at
login) and run:

```sh
gnome-extensions enable gnome-restore@al-maisan.github.io && systemctl --user enable --now gnome-restore.service
```

System-wide / packaging: `make install PREFIX=/usr DESTDIR=…` installs
`/usr/bin/gnome-restore`, the extension under
`/usr/share/gnome-shell/extensions/` and the unit under
`/usr/lib/systemd/user/`.

Logs: `journalctl --user -u gnome-restore` (add `-debug` to `ExecStart` for more).

## Development

```sh
make test    # unit tests with the race detector
make lint    # gofmt, go vet, staticcheck
make vuln    # govulncheck
make build   # bin/gnome-restore with version, commit and build time
```

## License

GPL-2.0-or-later
