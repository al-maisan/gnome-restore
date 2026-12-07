#!/usr/bin/env bash
# Installs the files of the deb package under <dest>: the binary, the shell
# extension, the systemd user unit, the man page and the docs. Shared by
# ppa/debian/rules and scripts/deb.sh, so the PPA package and the release
# .deb hold the same files. Run from the source tree; the PPA ships a copy of
# this script, so it also works for older tags.
# Usage: deb-layout.sh <dest> <binary> <version> <man-date>
set -euo pipefail

die() {
	echo "deb-layout: $*" >&2
	exit 1
}

(($# == 4)) || die "usage: $0 <dest> <binary> <version> <man-date>"
dest=$1 bin=$2 version=$3 man_date=$4
[[ $dest == /* ]] || die "dest must be an absolute path"
[[ -f $bin ]] || die "no binary '$bin'"
[[ $version =~ ^[0-9][0-9A-Za-z.+~]*$ ]] || die "invalid version '$version'"
[[ $man_date =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]] || die "invalid man date '$man_date'"
umask 022

uuid=gnome-restore@al-maisan.github.io
# The vendored copy in the PPA build, the module cache otherwise.
godbus=vendor/github.com/godbus/dbus/v5/LICENSE
if [[ ! -f $godbus ]]; then godbus=$(go list -m -f '{{.Dir}}' github.com/godbus/dbus/v5)/LICENSE; fi

doc=$dest/usr/share/doc/gnome-restore
install -Dpm 0755 "$bin" "$dest/usr/bin/gnome-restore"
install -Dpm 0644 -t "$dest/usr/share/gnome-shell/extensions/$uuid" "extension/$uuid"/*
install -d "$dest/usr/lib/systemd/user"
sed 's|@BINDIR@|/usr/bin|g' data/gnome-restore.service.in >"$dest/usr/lib/systemd/user/gnome-restore.service"
chmod 644 "$dest/usr/lib/systemd/user/gnome-restore.service"
install -Dpm 0644 -t "$doc" README.md
install -Dpm 0644 -t "$doc/assets" assets/*
install -Dpm 0644 -t "$doc/docs" docs/*.md
install -Dpm 0644 "$godbus" "$doc/LICENSE.godbus"
install -d "$dest/usr/share/man/man1"
sed -e "s/@VERSION@/$version/g" -e "s/@DATE@/$man_date/g" gnome-restore.1 >"$dest/usr/share/man/man1/gnome-restore.1"
chmod 644 "$dest/usr/share/man/man1/gnome-restore.1"
if grep -rn '@[A-Z]*@' "$dest/usr/share/man/man1/gnome-restore.1" "$dest/usr/lib/systemd/user/gnome-restore.service" >&2; then
	die "placeholder left"
fi
