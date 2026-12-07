# Sourced by the release scripts: the GitHub repo of origin. On failure they
# say why on stderr and return 1.
# shellcheck shell=bash

# Prints owner/name of the GitHub repo of origin.
origin_repo() {
	local url repo
	url=$(git remote get-url origin) || return 1
	repo=${url%.git}
	repo=${repo#*github.com[:/]}
	if [[ ! $repo =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]]; then
		echo "origin '$url' is not a GitHub repo" >&2
		return 1
	fi
	echo "$repo"
}
