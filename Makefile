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

.PHONY: build test lint vuln install uninstall clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o bin/gnome-restore ./cmd/gnome-restore

test:
	go test -race ./...

lint:
	test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)
	go vet ./...
	go tool staticcheck ./...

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
	rm -rf bin
