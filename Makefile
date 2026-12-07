VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT     ?= $(shell git rev-parse --short HEAD 2>/dev/null)
BUILD_TIME ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS    := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildTime=$(BUILD_TIME)

PREFIX      ?= /usr/local
BINDIR      ?= $(PREFIX)/bin
DATADIR     ?= $(PREFIX)/share
USERUNITDIR ?= $(PREFIX)/lib/systemd/user
EXTDIR      ?= $(DATADIR)/gnome-shell/extensions
UUID        := gnome-restore@al-maisan.github.io

# Packages are built from the newest stable tag at or below HEAD.
TAG        ?= $(shell git describe --tags --abbrev=0 --match 'v[0-9]*' --exclude '*-*' 2>/dev/null)
RPM_DIR    := $(or $(XDG_CACHE_HOME),$(HOME)/.cache)/gnome-restore/rpmbuild

.PHONY: build dist doc-version release ppa gen-spec srpm copr publish test test-ppa test-copr e2e lint vuln install uninstall clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o bin/gnome-restore ./cmd/gnome-restore

# Release archives, .deb packages + SHA256SUMS in dist/.
dist:
	VERSION='$(VERSION)' LDFLAGS='$(LDFLAGS)' scripts/dist.sh

# Sets the version of the download examples in the docs: make doc-version
# V=1.2.3, before tagging v1.2.3. 'make release' refuses stale ones.
doc-version:
	scripts/doc-version.sh set '$(V)'

# Needs a signed tag at HEAD, pushed to origin; signs SHA256SUMS with gpg.
release:
	scripts/release.sh

# Uploads TAG to the Ubuntu PPA for the Ubuntu releases that lack it; signs
# with gpg. Rebuild an uploaded version with PPA_REV=<next revision>.
ppa:
	ppa/build-ppa.sh '$(TAG)' $(PPA_REV)

# The RPM spec of TAG, from gnome-restore.spec.
gen-spec:
	install -d -m 700 $(RPM_DIR)/SPECS
	scripts/gen-spec.sh '$(TAG)' $(RPM_DIR)/SPECS/gnome-restore.spec

# The source RPM of TAG in $(RPM_DIR)/SRPMS.
srpm:
	scripts/srpm.sh '$(TAG)'

# Builds TAG in Fedora COPR for the supported Fedoras and arches that lack it.
# COPR_FORCE=1 rebuilds; COPR_CHROOTS="fedora-44-x86_64 ..." picks chroots.
copr:
	scripts/copr-build.sh '$(TAG)'

publish: release ppa copr

# The D-Bus tests start their own dbus-daemon; here they must not be skipped.
test:
	GR_REQUIRE_BUS=1 go test -race ./...

# Tests of the packaging scripts; no network.
test-ppa:
	ppa/build-ppa_test.sh
	scripts/pkg-changelog_test.sh
	scripts/deb_test.sh
	scripts/doc-version_test.sh
	scripts/go-version-check_test.sh

test-copr:
	scripts/copr-build_test.sh
	scripts/pkg-changelog_test.sh

# Against a real, headless gnome-shell on a private bus; needs make build
# first. See test/e2e.sh for what it needs installed.
e2e:
	test/e2e.sh

lint:
	test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)
	go vet ./...
	# the packages build (and test) on arm64 too; Stat_t differs there
	GOARCH=arm64 go vet ./...
	go tool staticcheck ./...
	shellcheck $$(git ls-files '*.sh')

vuln:
	go tool govulncheck ./...

# Local: make install PREFIX=$$HOME/.local USERUNITDIR=$$HOME/.config/systemd/user
# Packages: make install PREFIX=/usr DESTDIR=...
install: build
	install -Dm755 bin/gnome-restore $(DESTDIR)$(BINDIR)/gnome-restore
	install -Dm644 extension/$(UUID)/metadata.json $(DESTDIR)$(EXTDIR)/$(UUID)/metadata.json
	install -Dm644 extension/$(UUID)/extension.js $(DESTDIR)$(EXTDIR)/$(UUID)/extension.js
	install -d $(DESTDIR)$(USERUNITDIR)
	sed 's|@BINDIR@|$(BINDIR)|g' data/gnome-restore.service.in > $(DESTDIR)$(USERUNITDIR)/gnome-restore.service
	chmod 644 $(DESTDIR)$(USERUNITDIR)/gnome-restore.service

uninstall:
	rm -f $(DESTDIR)$(BINDIR)/gnome-restore $(DESTDIR)$(USERUNITDIR)/gnome-restore.service
	rm -rf $(DESTDIR)$(EXTDIR)/$(UUID)

clean:
	rm -rf bin dist
