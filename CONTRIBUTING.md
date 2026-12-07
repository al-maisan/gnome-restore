# Contributing

Bug reports and fixes are welcome. For anything bigger than a small fix,
please open an issue first. Read [docs/design.md](docs/design.md): it
explains the decisions a change should fit into.

## Development

```sh
make test       # unit tests with the race detector
make lint       # gofmt, go vet, staticcheck, shellcheck
make vuln       # govulncheck
make build      # bin/gnome-restore with version, commit and build time
make e2e        # against a real, headless gnome-shell (after make build)
make dist       # release archives, .deb packages + SHA256SUMS in dist/ (GNU tar, dpkg-deb)
make test-ppa   # tests of the deb packaging and release scripts
make test-copr  # tests of the COPR scripts
make srpm       # source RPM of the newest stable tag (rpmbuild)
```

`make lint` needs shellcheck (Fedora: `sudo dnf install ShellCheck`).
`make e2e` runs gnome-shell on a private session bus with a throwaway
HOME, so your desktop is not touched; it needs gnome-shell,
gnome-text-editor, gnome-calculator and PyGObject.

CI runs `lint`, `test`, `test-ppa`, `test-copr`, `vuln` and `dist` on every
pull request, `make e2e` against GNOME 50 (Ubuntu 26.04, Fedora 44) and 51
(Fedora 45), and builds the deb and rpm packages
(`scripts/pkg-build_test.sh`).

A new flag also goes into the man page, `gnome-restore.1`; `make test`
fails until it does. Check the rendering with `man -l gnome-restore.1`.

## Releasing

Once: create the Launchpad PPA `al-maisan/gnome-restore`
(https://launchpad.net/~al-maisan/+activate-ppa) and the COPR project
(`copr-cli create gnome-restore --chroot fedora-44-x86_64`; `make copr`
enables the other chroots).

1. Set the version of the download examples in the docs
   (`docs/install.md`): `make doc-version V=1.2.3`, then merge that change.
   `make release` refuses a stable tag whose docs show another version.
2. On an up-to-date `main`, tag the release commit with a signed tag and
   push it: `git tag -s v1.2.3 -m v1.2.3 && git push origin v1.2.3`
3. Run `make release` as `al-maisan` (`unset GITHUB_TOKEN` if it holds
   another account's token). It stops unless the tree is clean, HEAD is on
   `main` of `origin`, and the one `v*` tag at HEAD is signed by the
   release key (`RELEASE_KEY`) and is the same tag object on GitHub. Then
   it runs `lint`, `test`, `test-ppa`, `test-copr` and `vuln`, builds
   `dist/` (with `.deb` packages for amd64 and arm64 for a stable
   release, so it needs `dpkg-deb`: `sudo dnf install dpkg`), signs
   `SHA256SUMS` with the release key and creates the GitHub release with
   `gh`.
4. Run `make ppa` to upload the tag to `ppa:al-maisan/gnome-restore` for
   Ubuntu 26.04 and 26.10. It builds the source package of the newest
   stable tag at or below HEAD (`TAG`) with the vendored modules, so
   Launchpad builds it offline, and signs it with the release key.
   Ubuntu releases that already have the version are skipped; after a
   packaging fix, `make ppa PPA_REV=2` uploads the next revision with the
   same orig tarball. Launchpad lists an upload only once it has
   processed it, minutes later; until then, or an hour at most, `make ppa`
   stops instead of uploading again, and a send it never lists keeps its
   revision (`~/.cache/gnome-restore/ppa-sent`). The packaging
   (`ppa/debian`, `scripts/deb-layout.sh`) comes from the checkout, so a
   fix also applies to older tags. It needs `go`, `curl`, `python3`,
   `debuild` and `dput`.
5. Run `make copr` to build the tag in COPR `al-maisan/gnome-restore`. It
   builds for every Fedora that is released and still maintained, on
   x86_64 and aarch64, and enables new chroots in the project. Chroots
   that already have the version are skipped; `COPR_FORCE=1` rebuilds,
   `COPR_CHROOTS="fedora-44-x86_64"` picks chroots. It uploads a source
   RPM (`make srpm`; packaging from `gnome-restore.spec` in the checkout)
   with `copr-cli`, so it needs a COPR API token in `~/.config/copr` but no
   key touch. It also needs `rpmbuild`.

`make publish` runs `release`, `ppa` and `copr`.

The package changelogs list the commits since the previous GitHub release,
so run `make ppa` and `make copr` after `make release`.

Release builds use the official Go toolchain pinned in `.go-version`.
`make release` stops when a newer Go patch release is out;
`RELEASE_GO=go1.x.y` overrides the toolchain and skips that check. CI uses
the same toolchain; its daily run on `main` fails when `govulncheck` finds
an advisory or a newer Go patch release is out
(`scripts/go-version-check.sh`): bump `.go-version` in a PR.

Release builds use the commit time as build time, so the archives are
reproducible:
`git checkout v1.2.3 && GOTOOLCHAIN=<Go version from gnome-restore -version> make dist VERSION=v1.2.3 BUILD_TIME=<build time from gnome-restore -version>`
gives the same `SHA256SUMS` (for the `.deb` files, given the same
`dpkg-deb` and xz versions).

## Guidelines

- Keep dependencies at the standard library plus godbus. A new dependency
  needs a good reason.
- New behaviour comes with tests. Logic that can be pure (see
  `internal/daemon`'s `Restorer` and `Tracker`) should be pure.
- Never log window titles: they can hold private data.
- Update the docs in the same pull request.
