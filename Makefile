GO ?= go
PREFIX ?= /usr/local
DESTDIR ?=
BINDIR ?= $(PREFIX)/bin

.PHONY: all build test vet fmt install uninstall clean

all: build

build: desert-signal

desert-signal: $(wildcard *.go) go.mod $(wildcard snapshots/*.json)
	$(GO) build -buildvcs=false -trimpath -o desert-signal .

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

fmt:
	$(GO) fmt ./...

install: desert-signal
	install -d "$(DESTDIR)$(BINDIR)"
	install -m 0755 desert-signal "$(DESTDIR)$(BINDIR)/desert-signal"

uninstall:
	rm -f "$(DESTDIR)$(BINDIR)/desert-signal"

clean:
	rm -f desert-signal
