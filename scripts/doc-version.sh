#!/usr/bin/env bash
# The release version in the download examples of the docs.
#   doc-version.sh set X.Y.Z    rewrites them; run before tagging vX.Y.Z
#   doc-version.sh check X.Y.Z  fails if one shows another version
# Only the examples: "gnome-restore_<version>_" and "gnome-restore_<version>-1_"
# file names and "example: v<version>". The v1.2.3 placeholders stay. check
# also fails if a file has no example at all, so a rewording can't drop the
# guard of make release.
set -euo pipefail
cd "${DOC_ROOT:-$(dirname "$0")/..}"

files=(docs/install.md)
ver='[0-9]+\.[0-9]+\.[0-9]+'
usage() {
	echo "usage: $0 set|check X.Y.Z" >&2
	exit 2
}
(($# == 2)) && [[ $1 == set || $1 == check ]] && [[ $2 =~ ^$ver$ ]] || usage
v=$2
for f in "${files[@]}"; do
	[[ -f $f ]] || {
		echo "doc-version: $f is missing" >&2
		exit 1
	}
done
case $1 in
set)
	sed -E -i "s/gnome-restore_$ver(-1)?_/gnome-restore_$v\1_/g; s/example: v$ver([^0-9]|$)/example: v$v\1/g" "${files[@]}"
	;;
check)
	pat="gnome-restore_$ver(-1)?_|example: v$ver([^0-9]|$)"
	for f in "${files[@]}"; do
		grep -qE "$pat" "$f" || {
			echo "doc-version: no version example in $f; was it reworded?" >&2
			exit 1
		}
	done
	found=$(grep -nEo "$pat" "${files[@]}")
	cur=${v//./\\.}
	stale=$(grep -vE "gnome-restore_$cur(-1)?_|example: v$cur([^0-9]|$)" <<<"$found" || true)
	if [[ -n $stale ]]; then
		echo "doc-version: the download examples show another version than $v; run: make doc-version V=$v" >&2
		echo "$stale" >&2
		exit 1
	fi
	;;
*) usage ;;
esac
