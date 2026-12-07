#!/usr/bin/env bash
# Tests for doc-version.sh: make test-ppa
# shellcheck disable=SC2016 # the backticks are Markdown, not commands
set -uo pipefail

dir=$(cd "$(dirname "$0")/.." && pwd)
fail=0
check() { # check <name> <want> <got>
	if [[ $2 == "$3" ]]; then echo "ok   - $1"; else echo "FAIL - $1: want '$2', got '$3'"; fail=1; fi
}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/docs"
dv() { DOC_ROOT=$tmp "$dir/scripts/doc-version.sh" "$@" 2>/dev/null; }

cat >"$tmp/docs/install.md" <<'EOT'
[verify it](#verify-a-download), then install it (example: v1.2.0 on
sudo apt install ./gnome-restore_1.2.0-1_amd64.deb
tar -xzf gnome-restore_1.2.0_linux_amd64.tar.gz && cd gnome-restore_1.2.0_linux_amd64
`gnome-restore_1.2.0-1_amd64.deb: OK`; git tag -s v1.2.3
EOT

dv check 1.2.0
check "current version passes" 0 $?
dv check 1.3.2
check "stale version fails" 1 $?
dv set 1.3.2
check "set" 0 $?
dv check 1.3.2
check "set version passes" 0 $?
want='[verify it](#verify-a-download), then install it (example: v1.3.2 on
sudo apt install ./gnome-restore_1.3.2-1_amd64.deb
tar -xzf gnome-restore_1.3.2_linux_amd64.tar.gz && cd gnome-restore_1.3.2_linux_amd64
`gnome-restore_1.3.2-1_amd64.deb: OK`; git tag -s v1.2.3'
check "install.md: examples set, placeholder kept" "$want" "$(cat "$tmp/docs/install.md")"
printf 'example: v1.3.2\nexample: v1.3.1.\n' >"$tmp/docs/install.md"
dv set 1.3.3
check "set at a line end and before a dot" "$(printf 'example: v1.3.3\nexample: v1.3.3.')" "$(cat "$tmp/docs/install.md")"
dv check 1.3.3
check "check at a line end" 0 $?
: >"$tmp/docs/install.md"
dv check 1.3.3
check "a file without an example fails" 1 $?
rm "$tmp/docs/install.md"
dv check 1.3.3
check "a missing file fails" 1 $?
dv set v1.3.2
check "a v prefix is refused" 2 $?
dv bump 1.3.2
check "an unknown command is refused" 2 $?
check "the real docs pass at their version" 0 "$("$dir/scripts/doc-version.sh" check "$(grep -oE 'example: v[0-9]+\.[0-9]+\.[0-9]+' "$dir/docs/install.md" | head -1 | cut -dv -f2)" >/dev/null 2>&1; echo $?)"

exit "$fail"
