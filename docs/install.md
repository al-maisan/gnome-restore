# Installing gnome-restore

Needs GNOME Shell 50 or 51 (Ubuntu 26.04 and 26.10, Fedora 44 and 45).
Install it the easiest way you can, then [turn it on](#turn-it-on).

## Ubuntu 26.04 and 26.10: PPA

amd64, arm64, from [`ppa:al-maisan/gnome-restore`](https://launchpad.net/~al-maisan/+archive/ubuntu/gnome-restore):

```sh
sudo add-apt-repository ppa:al-maisan/gnome-restore && sudo apt install gnome-restore
```

## Fedora 44 and 45: COPR

x86_64, aarch64, from [`al-maisan/gnome-restore`](https://copr.fedorainfracloud.org/coprs/al-maisan/gnome-restore/):

```sh
sudo dnf copr enable al-maisan/gnome-restore && sudo dnf install gnome-restore
```

Both packages install `/usr/bin/gnome-restore` with its man page, the
extension in `/usr/share/gnome-shell/extensions/` and the systemd user
unit (not enabled), and are updated with the system (`apt upgrade`,
`dnf upgrade`). The docs are in `/usr/share/doc/gnome-restore`.

## Other Debian-based systems: `.deb`

amd64, arm64. Download the `.deb` for your system from the
[releases page](https://github.com/al-maisan/gnome-restore/releases)
together with `SHA256SUMS` and `SHA256SUMS.asc` into one directory,
[verify it](#verify-a-download), then install it (example: v0.1.0 on
amd64):

```sh
sudo apt install ./gnome-restore_0.1.0-1_amd64.deb
```

It installs the same as the PPA package, but updates are by hand: install
the next release's `.deb` the same way.

## Any Linux: release archive

amd64, arm64. Download the archive and the checksum files as above,
[verify it](#verify-a-download), then unpack it and install the binary,
the extension and the unit (example: v0.1.0 on amd64):

```sh
tar -xzf gnome-restore_0.1.0_linux_amd64.tar.gz && cd gnome-restore_0.1.0_linux_amd64 && sudo install -m 755 gnome-restore /usr/local/bin/ && sudo cp -r extension/gnome-restore@al-maisan.github.io /usr/share/gnome-shell/extensions/ && sudo install -m 644 gnome-restore.service /usr/lib/systemd/user/
```

The archive also holds the man page (`gnome-restore.1`), the README and
the docs.

## From source

Go 1.26 or newer, from a clone:

```sh
make install PREFIX=$HOME/.local USERUNITDIR=$HOME/.config/systemd/user
```

## Turn it on

GNOME on Wayland only finds new extensions at login: log out and back in
once after installing, then enable the extension and the service:

```sh
gnome-extensions enable gnome-restore@al-maisan.github.io && systemctl --user enable --now gnome-restore.service
```

From then on the layout is saved while you work and restored after each
login. Logs: `journalctl --user -u gnome-restore`.

## Verify a download

In the directory with the download, `SHA256SUMS` and `SHA256SUMS.asc`:

1. Import the release key:

   ```sh
   curl -s https://github.com/al-maisan.gpg | gpg --import
   ```

   You should see `key 1E0A288397AE739E: public key "Muharem Hrnjadovic
   …" imported` (or `not changed`). Lines such as `signatures not checked
   due to missing keys` and `no ultimately trusted keys found` are normal.

2. Check the signature of the checksums:

   ```sh
   gpg --verify SHA256SUMS.asc SHA256SUMS
   ```

   You should see `Good signature from "Muharem Hrnjadovic …"` and
   `using RSA key 753B6ECF2B458FF3D19D568C1E0A288397AE739E`. The warning
   that the key is not certified is expected; any other key, or `BAD
   signature`, means stop.

3. Check the download against them:

   ```sh
   sha256sum --ignore-missing -c SHA256SUMS
   ```

   You should see your file's name followed by `OK`, e.g.
   `gnome-restore_0.1.0-1_amd64.deb: OK`.

For a script, this checks the same and fails unless the release key
signed:

```sh
gpg --status-fd 1 --verify SHA256SUMS.asc SHA256SUMS 2>/dev/null | grep -q '^\[GNUPG:\] VALIDSIG .* 753B6ECF2B458FF3D19D568C1E0A288397AE739E$' && sha256sum --ignore-missing -c SHA256SUMS
```
