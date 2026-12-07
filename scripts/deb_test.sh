#!/usr/bin/env bash
# Tests for deb.sh and deb-layout.sh: make test-ppa
# Needs dpkg-deb; no network once the Go module cache has godbus.
set -uo pipefail

dir=$(cd "$(dirname "$0")/.." && pwd)
fail=0
check() { # check <name> <want> <got>
	if [[ $2 == "$3" ]]; then echo "ok   - $1"; else echo "FAIL - $1: want '$2', got '$3'"; fail=1; fi
}
builds() { if "$dir/scripts/deb.sh" "$@" >/dev/null 2>&1; then echo yes; else echo no; fi; }

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
printf '#!/bin/sh\n' >"$tmp/bin"
mtime=1767225600 # 2026-01-01
for d in a b; do
	"$dir/scripts/deb.sh" "$tmp/bin" 1.2.3 arm64 "$mtime" "$tmp/$d.deb" >/dev/null || { echo "FAIL - build"; exit 1; }
done
check "same inputs, same .deb" "$(sha256sum <"$tmp/a.deb")" "$(sha256sum <"$tmp/b.deb")"

f() { dpkg-deb -f "$tmp/a.deb" "$1"; }
check "version" "1.2.3-1" "$(f Version)"
check "arch" "arm64" "$(f Architecture)"
check "depends: gnome-shell, no substvars" "gnome-shell (>= 50)" "$(f Depends)"
check "fields from ppa/debian/control" "$(grep -E '^(Maintainer|Section|Homepage):' "$dir/ppa/debian/control" | sort)" \
	"$(dpkg-deb -f "$tmp/a.deb" Maintainer Section Homepage | sort)"
check "description from ppa/debian/control" "$(sed -n '/^Description:/,$p' "$dir/ppa/debian/control" | sed 's/^Description: //')" "$(f Description)"

list=$(dpkg-deb -c "$tmp/a.deb" | awk '{ print $2, $6 }')
check "owned by root" "root/root" "$(awk '{ print $1 }' <<<"$list" | sort -u)"
check "mtime" "$(date -u -d "@$mtime" '+%Y-%m-%d %H:%M')" "$(TZ=UTC dpkg-deb -c "$tmp/a.deb" | awk '{ print $4, $5 }' | sort -u)"
paths=$(awk '{ print $2 }' <<<"$list")
ext=./usr/share/gnome-shell/extensions/gnome-restore@al-maisan.github.io
for p in ./usr/bin/gnome-restore ./usr/lib/systemd/user/gnome-restore.service "$ext/extension.js" "$ext/metadata.json" \
	./usr/share/man/man1/gnome-restore.1.gz ./usr/share/doc/gnome-restore/copyright ./usr/share/doc/gnome-restore/LICENSE.godbus \
	./usr/share/doc/gnome-restore/changelog.Debian.gz ./usr/share/doc/gnome-restore/assets/logo.svg \
	./usr/share/lintian/overrides/gnome-restore; do
	check "has $p" yes "$(grep -qxF -- "$p" <<<"$paths" && echo yes || echo no)"
done
check "every extension file" "$(cd "$dir/extension/gnome-restore@al-maisan.github.io" && ls)" "$(sed -n "s,^$ext/\(.\),\1,p" <<<"$paths")"
check "every doc" "$(cd "$dir" && ls docs/*.md)" "$(sed -n 's,^\./usr/share/doc/gnome-restore/\(docs/.*\.md\)$,\1,p' <<<"$paths")"

dpkg-deb -R "$tmp/a.deb" "$tmp/x"
check "md5sums match" "" "$(cd "$tmp/x" && md5sum --quiet -c DEBIAN/md5sums 2>&1)"
check "md5sums list every file" "$(cd "$tmp/x" && find . -path ./DEBIAN -prune -o -type f -printf '%P\n' | LC_ALL=C sort)" \
	"$(awk '{ print $2 }' "$tmp/x/DEBIAN/md5sums")"
check "man page filled in" "1" "$(zcat "$tmp/x/usr/share/man/man1/gnome-restore.1.gz" | grep -c '^\.TH GNOME\\-RESTORE 1 "2026-01-01" "gnome-restore 1.2.3"')"
check "unit runs /usr/bin/gnome-restore" "ExecStart=/usr/bin/gnome-restore" "$(grep ^ExecStart= "$tmp/x/usr/lib/systemd/user/gnome-restore.service")"
check "changelog version" "gnome-restore (1.2.3-1) stable; urgency=medium" "$(zcat "$tmp/x/usr/share/doc/gnome-restore/changelog.Debian.gz" | head -1)"
check "maintainer scripts parse" "" "$(for s in postinst postrm; do sh -n "$tmp/x/DEBIAN/$s" 2>&1; done)"
check "no preinst or prerm" no "$([[ -e $tmp/x/DEBIAN/preinst || -e $tmp/x/DEBIAN/prerm ]] && echo yes || echo no)"
check "postinst handles the user unit" "gnome-restore.service" "$(sed -n "s/.*--user update-state '\([^']*\)' >.*/\1/p" "$tmp/x/DEBIAN/postinst")"
# enable only re-creates the links of a unit that was enabled before
check "postinst enables only what was enabled" "1 1" \
	"$(grep -c 'helper --user enable' "$tmp/x/DEBIAN/postinst") $(grep -B2 'helper --user enable' "$tmp/x/DEBIAN/postinst" | grep -c 'was-enabled')"
check "postrm purges the user unit" "gnome-restore.service" "$(sed -n "s/.*--user purge '\(.*\)' >.*/\1/p" "$tmp/x/DEBIAN/postrm")"

check "rejects prerelease version" no "$(builds "$tmp/bin" 1.2.3-rc1 arm64 "$mtime" "$tmp/c.deb")"
check "rejects unknown arch" no "$(builds "$tmp/bin" 1.2.3 armhf "$mtime" "$tmp/c.deb")"
check "rejects missing binary" no "$(builds "$tmp/nope" 1.2.3 arm64 "$mtime" "$tmp/c.deb")"
check "rejects bad mtime" no "$(builds "$tmp/bin" 1.2.3 arm64 1e9 "$tmp/c.deb")"
check "rejects non-.deb output" no "$(builds "$tmp/bin" 1.2.3 arm64 "$mtime" "$tmp/c.tar")"
check "layout rejects relative dest" no \
	"$(cd "$dir" && scripts/deb-layout.sh rel "$tmp/bin" 1.2.3 2026-01-01 >/dev/null 2>&1 && echo yes || echo no)"

exit "$fail"
