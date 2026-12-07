#!/usr/bin/env bash
# Builds the source RPM of a stable release tag in the per-user
# ~/.cache/gnome-restore/rpmbuild and prints its path. Run via 'make srpm'.
# Usage: scripts/srpm.sh <tag>
set -euo pipefail
cd "$(dirname "$0")/.."

die() {
	echo "srpm: $*" >&2
	exit 1
}

(($# == 1)) || die "usage: $0 <tag>"
tag=$1
# shellcheck source=release-key.sh
source scripts/release-key.sh
# COPR signs what it builds: build only what the release key tagged.
tag_signed "$tag" . || die "tag '$tag' is not signed by $release_key"
# A fixed /tmp path could be pre-created by another user.
dir=${XDG_CACHE_HOME:-$HOME/.cache}/gnome-restore/rpmbuild
rm -rf "$dir"
install -d -m 700 "$dir"
mkdir "$dir/SOURCES" "$dir/SPECS" "$dir/SRPMS"
scripts/gen-spec.sh "$tag" "$dir/SPECS/gnome-restore.spec"
scripts/src-tarball.sh "$tag" "$dir/SOURCES/gnome-restore-${tag#v}.tar.gz" >&2
rpmbuild -bs --define "_topdir $dir" "$dir/SPECS/gnome-restore.spec" >&2
srpms=("$dir"/SRPMS/gnome-restore-"${tag#v}"-*.src.rpm)
[[ -f ${srpms[0]} && ${#srpms[@]} == 1 ]] || die "expected one source RPM in $dir/SRPMS"
echo "${srpms[0]}"
