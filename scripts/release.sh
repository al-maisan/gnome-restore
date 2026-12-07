#!/usr/bin/env bash
# Publishes a GitHub release for the signed tag at HEAD. Run via 'make release'.
# Signs dist/SHA256SUMS with the release key.
set -euo pipefail
cd "$(dirname "$0")/.."

# shellcheck source=release-key.sh
source scripts/release-key.sh
# shellcheck source=release-lib.sh
source scripts/release-lib.sh

die() {
	echo "release: $*" >&2
	exit 1
}

# Official toolchain from .go-version, which CI checks daily, so anyone can
# rebuild the same archives. Bump it with new Go patch releases.
go_version=$(<.go-version)
[[ $go_version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die ".go-version '$go_version' is not MAJOR.MINOR.PATCH"
export GOTOOLCHAIN=${RELEASE_GO:-go$go_version}
# Even if the daily CI run is off: no release on an outdated Go patch.
# RELEASE_GO picks the toolchain on purpose, so it skips this.
[[ -n ${RELEASE_GO:-} ]] || scripts/go-version-check.sh || exit 1

[[ -z $(git status --porcelain) ]] || die "working tree not clean"

repo=$(origin_repo) || exit 1
remote=https://github.com/$repo.git

mapfile -t tags < <(git tag --points-at HEAD 'v*')
((${#tags[@]} == 1)) || die "need exactly one v* tag at HEAD, found ${#tags[@]}: ${tags[*]}"
tag=${tags[0]}
[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || die "tag '$tag' is not vMAJOR.MINOR.PATCH[-PRE]"
tag_signed "$tag" . || die "tag '$tag' is not signed by $release_key"
# The packages ship the docs: their download examples must show this version.
if [[ $tag != *-* ]]; then scripts/doc-version.sh check "${tag#v}" || die "docs not at $tag"; fi

# The remote tag must be this very tag object, not just point to HEAD.
refs=$(git ls-remote "$remote" "refs/tags/$tag" "refs/tags/$tag^{}")
[[ $(awk -v r="refs/tags/$tag" '$2 == r { print $1 }' <<<"$refs") == "$(git rev-parse "refs/tags/$tag")" ]] ||
	die "tag '$tag' on $repo is missing or is another tag object"
[[ $(awk -v r="refs/tags/$tag^{}" '$2 == r { print $1 }' <<<"$refs") == "$(git rev-parse HEAD)" ]] ||
	die "tag '$tag' on $repo points to another commit"

main=$(git ls-remote "$remote" refs/heads/main | cut -f1)
git cat-file -e "$main^{commit}" 2>/dev/null || die "main of $repo ($main) is not local; fetch it first"
git merge-base --is-ancestor HEAD "$main" || die "HEAD is not on main of $repo"

make lint test test-ppa test-copr vuln
# Commit time as build time: anyone can rebuild the same archives.
make dist VERSION="$tag" BUILD_TIME="$(TZ=UTC git log -1 --format=%cd --date=format-local:%Y-%m-%dT%H:%M:%SZ)"
gpg --local-user "$release_key" --armor --detach-sign --output dist/SHA256SUMS.asc dist/SHA256SUMS
gpg --status-fd 1 --verify dist/SHA256SUMS.asc dist/SHA256SUMS 2>/dev/null | signed_by_release_key ||
	die "SHA256SUMS.asc does not verify with $release_key"

pre=()
if [[ $tag == *-* ]]; then pre=(--prerelease); fi
shopt -s nullglob
debs=(dist/*.deb) # stable releases only
shopt -u nullglob
gh release create "$tag" --repo "$repo" --verify-tag --title "$tag" --generate-notes "${pre[@]}" \
	--notes "Built with $(go env GOVERSION). Verify a download: see docs/install.md." \
	dist/*.tar.gz "${debs[@]}" dist/SHA256SUMS dist/SHA256SUMS.asc

