# Copyright (c) 2026 Zach
# SPDX-License-Identifier: MIT

APP := mochimux
MODULE := github.com/IMetZach/mochimux
# Command-line or environment VERSION wins (tagged releases pass the git tag
# without a leading v). Otherwise the VERSION file is the development stamp.
VERSION ?= $(shell cat VERSION)
export VERSION
COMMIT := $(shell git rev-parse --short=12 HEAD 2>/dev/null || echo unknown)
DATE := $(shell date -u +%Y-%m-%d)
LDFLAGS := -s -w \
	-X $(MODULE)/internal/version.stamped=$(VERSION) \
	-X $(MODULE)/internal/version.commit=$(COMMIT) \
	-X $(MODULE)/internal/version.date=$(DATE)
CMD := ./cmd/mochimux
PREFIX ?= /usr
DESTDIR ?=
BINDIR := $(DESTDIR)$(PREFIX)/bin
DOCDIR := $(DESTDIR)$(PREFIX)/share/doc/$(APP)
LICENSEDIR := $(DESTDIR)$(PREFIX)/share/licenses/$(APP)

export CGO_ENABLED := 0
export GOTOOLCHAIN := local

.PHONY: build install test vet tidy clean dist deb rpm homebrew packages package-dry-run

build:
	mkdir -p bin
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/$(APP) $(CMD)

install: build
	install -d $(BINDIR) $(DOCDIR) $(LICENSEDIR)
	install -m 0755 bin/$(APP) $(BINDIR)/$(APP)
	install -m 0644 LICENSE README.md $(DOCDIR)/
	install -m 0644 LICENSE $(LICENSEDIR)/LICENSE

test:
	go test -count=1 ./...

vet:
	go vet ./...

tidy:
	go mod tidy -diff

clean:
	rm -rf bin dist

dist: build
	./scripts/package.sh dist

deb:
	./scripts/package.sh deb

rpm:
	./scripts/package.sh rpm

homebrew:
	./scripts/package.sh homebrew

packages:
	./scripts/package.sh all

package-dry-run:
	./scripts/package.sh dry-run
