#!/usr/bin/env bash
# Builds the binary deb (as the PPA does) or rpm (as COPR does) from HEAD
# under a throwaway unsigned tag, and checks it. CI runs it in Ubuntu and
# Fedora containers; it needs network for the GitHub release list.
#   deb: needs dpkg-buildpackage, debhelper, golang-any (>= 1.26), git, curl
#   rpm: needs rpmbuild, systemd-rpm-macros, golang (>= 1.26), git, curl
# Usage: scripts/pkg-build_test.sh deb|rpm
set -uo pipefail

src=$(cd "$(dirname "$0")/.." && pwd)
kind=${1:-}
[[ $kind == deb || $kind == rpm ]] || { echo "usage: $0 deb|rpm" >&2; exit 2; }
fail=0
check() { # check <name> <want> <got>
	if [[ $2 == "$3" ]]; then echo "ok   - $1"; else echo "FAIL - $1: want '$2', got '$3'"; fail=1; fi
}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
# A clone with the working tree committed and tagged, so the scripts see a tag.
git clone -q "$src" "$tmp/repo" || exit 1
(cd "$src" && git ls-files -coz --exclude-standard | tar --null -T - -cf -) | tar -xf - -C "$tmp/repo" || exit 1
cd "$tmp/repo" || exit 1
git remote set-url origin https://github.com/al-maisan/gnome-restore.git
g() { git -c user.name=t -c user.email=t@t -c commit.gpgsign=false -c tag.gpgsign=false "$@"; }
g add -A && g commit -q --allow-empty -m "pkg-build test" && g tag v0.0.1 || exit 1
commit=$(git rev-parse --short HEAD)

if [[ $kind == deb ]]; then
	# shellcheck source=../ppa/build-ppa.sh
	source ppa/build-ppa.sh
	set +e
	scripts/src-tarball.sh v0.0.1 "$tmp/gnome-restore_0.0.1.orig.tar.gz" >/dev/null || exit 1
	tar -xzf "$tmp/gnome-restore_0.0.1.orig.tar.gz" -C "$tmp"
	release=$(. /etc/os-release && echo "$VERSION_CODENAME")
	debianize "$tmp/repo" "$tmp/gnome-restore-0.0.1" v0.0.1 "$commit" "0.0.1-1ppa1~${release}1" "$release" || exit 1
	(cd "$tmp/gnome-restore-0.0.1" && dpkg-buildpackage -b -us -uc >"$tmp/build.log" 2>&1) || { tail -40 "$tmp/build.log"; exit 1; }
	deb=$tmp/gnome-restore_0.0.1-1ppa1~${release}1_$(dpkg --print-architecture).deb
	check "built" yes "$([[ -f $deb ]] && echo yes || echo no)"
	dpkg-deb -R "$deb" "$tmp/x"
	check "depends on gnome-shell" yes "$(dpkg-deb -f "$deb" Depends | grep -q 'gnome-shell (>= 50)' && echo yes || echo no)"
	check "version in the binary" "gnome-restore v0.0.1 ($commit" "$("$tmp/x/usr/bin/gnome-restore" -version | cut -d, -f1)"
	# The release .deb ships copies of debhelper's scripts (scripts/deb/):
	# they must match what debhelper makes, up to its version.
	body() { grep -v '^#' "$1" | sed '/^$/d'; }
	for s in postinst postrm prerm preinst; do
		want=no
		if [[ -f $src/scripts/deb/$s ]]; then want=$(body "$src/scripts/deb/$s"); fi
		got=no
		if [[ -f $tmp/x/DEBIAN/$s ]]; then got=$(body "$tmp/x/DEBIAN/$s"); fi
		check "scripts/deb/$s matches debhelper" "$want" "$got"
	done
	# The release .deb and the PPA package hold the same files.
	VERSION=v0.0.1 LDFLAGS="-X main.version=v0.0.1" scripts/dist.sh >/dev/null || exit 1
	arch=$(dpkg --print-architecture)
	files() { dpkg-deb -c "$1" | awk '{ print $6 }' | grep -v '/$' | sort; }
	check "same files as the release .deb" "$(files "dist/gnome-restore_0.0.1-1_$arch.deb")" "$(files "$deb")"
else
	mkdir -p "$tmp/rpm/SOURCES" "$tmp/rpm/SPECS"
	scripts/gen-spec.sh v0.0.1 "$tmp/rpm/SPECS/gnome-restore.spec" 2>/dev/null || exit 1
	scripts/src-tarball.sh v0.0.1 "$tmp/rpm/SOURCES/gnome-restore-0.0.1.tar.gz" >/dev/null || exit 1
	rpmbuild -bb --define "_topdir $tmp/rpm" "$tmp/rpm/SPECS/gnome-restore.spec" >"$tmp/build.log" 2>&1 || { tail -40 "$tmp/build.log"; exit 1; }
	rpm=$(find "$tmp/rpm/RPMS" -name 'gnome-restore-0.0.1-*.rpm' ! -name '*debug*' | head -1)
	check "built" yes "$([[ -f $rpm ]] && echo yes || echo no)"
	list=$(rpm -qlp "$rpm")
	for p in /usr/bin/gnome-restore /usr/lib/systemd/user/gnome-restore.service \
		/usr/share/gnome-shell/extensions/gnome-restore@al-maisan.github.io/extension.js \
		/usr/share/gnome-shell/extensions/gnome-restore@al-maisan.github.io/metadata.json \
		/usr/share/man/man1/gnome-restore.1.gz /usr/share/licenses/gnome-restore/LICENSE.godbus; do
		check "has $p" yes "$(grep -qxF "$p" <<<"$list" && echo yes || echo no)"
	done
	check "requires gnome-shell" yes "$(rpm -qp --requires "$rpm" | grep -qx 'gnome-shell >= 50' && echo yes || echo no)"
	rpm2cpio "$rpm" | (mkdir -p "$tmp/x" && cd "$tmp/x" && cpio -idm --quiet)
	check "unit runs /usr/bin/gnome-restore" "ExecStart=/usr/bin/gnome-restore" "$(grep ^ExecStart= "$tmp/x/usr/lib/systemd/user/gnome-restore.service")"
	check "version in the binary" "gnome-restore v0.0.1 ($commit" "$("$tmp/x/usr/bin/gnome-restore" -version | cut -d, -f1)"
fi
exit "$fail"
