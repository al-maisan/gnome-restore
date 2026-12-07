#!/usr/bin/env bash
# Builds the release archives, the .deb packages (stable versions only) and
# SHA256SUMS in dist/. Run via 'make dist'.
# Needs GNU tar (for reproducible archives) and dpkg-deb.
set -euo pipefail
cd "$(dirname "$0")/.."

: "${VERSION:?}" "${LDFLAGS:?}"
if [[ ! $VERSION =~ ^[0-9A-Za-z][0-9A-Za-z._+-]*$ ]]; then
	echo "dist: invalid VERSION '$VERSION'" >&2
	exit 1
fi

# Same output whatever the caller's environment says.
export CGO_ENABLED=0 GOAMD64=v1 GOARM64=v8.0 GOFLAGS='' GOEXPERIMENT=''

# GNOME only: Linux only.
targets=(linux/amd64 linux/arm64)
uuid=gnome-restore@al-maisan.github.io
mtime=$(git log -1 --format=%ct)
man_date=$(date -u -d "@$mtime" +%Y-%m-%d)
godbus=$(go list -m -f '{{.Dir}}' github.com/godbus/dbus/v5)/LICENSE
# Packages get stable releases only, as the PPA does.
debs=
if [[ $VERSION =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then debs=1; else echo "dist: $VERSION is not a stable release: no .deb"; fi

rm -rf dist
mkdir dist
for t in "${targets[@]}"; do
	os=${t%/*} arch=${t#*/}
	name=gnome-restore_${VERSION#v}_${os}_${arch}
	stage=dist/$name
	mkdir -p "$stage/extension"
	echo "dist: $name"
	GOOS=$os GOARCH=$arch go build -trimpath -ldflags "$LDFLAGS" -o "$stage/gnome-restore" ./cmd/gnome-restore
	cp -R README.md LICENSE assets docs "$stage/"
	cp "$godbus" "$stage/LICENSE.godbus"
	cp -R "extension/$uuid" "$stage/extension/"
	# For the install from the archive (docs/install.md): binary in /usr/local/bin.
	sed 's|@BINDIR@|/usr/local/bin|g' data/gnome-restore.service.in >"$stage/gnome-restore.service"
	sed -e "s/@VERSION@/${VERSION#v}/g" -e "s/@DATE@/$man_date/g" gnome-restore.1 >"$stage/gnome-restore.1"
	if grep -n '@[A-Z]*@' "$stage/gnome-restore.1" "$stage/gnome-restore.service" >&2; then
		echo "dist: placeholder left" >&2
		exit 1
	fi
	tar --sort=name --owner=0 --group=0 --numeric-owner --mode=go-w,a+rX \
		--mtime="@$mtime" -C dist -cf - "$name" | gzip -9n >"$stage.tar.gz"
	if [[ -n $debs ]]; then
		scripts/deb.sh "$stage/gnome-restore" "${VERSION#v}" "$arch" "$mtime" "dist/gnome-restore_${VERSION#v}-1_$arch.deb"
	fi
	rm -rf "$stage"
done
(cd dist && shopt -s nullglob && sha256sum -- *.tar.gz *.deb >SHA256SUMS)
