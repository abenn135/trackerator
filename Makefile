.PHONY: build test serve install

PORT ?= 8080
BINDIR ?= $(HOME)/bin

build:
	mkdir -p bin
	go build -o bin/trackerator .

test:
	go test ./...

serve: build
	./bin/trackerator serve -port "$(PORT)"

# Installs copies, not links, so the installed commands don't depend on this
# checkout. The old files are removed first because install refuses to copy a
# file onto a link that points back to it.
install: build
	intellij/install-plugin.sh
	mkdir -p "$(BINDIR)"
	rm -f "$(BINDIR)/trackerator" "$(BINDIR)/trackerator-ide"
	install -m 0755 bin/trackerator intellij/bin/trackerator-ide "$(BINDIR)"
	@echo "Installed trackerator and trackerator-ide in $(BINDIR)."
	@case ":$$PATH:" in *":$(BINDIR):"*) ;; *) echo "$(BINDIR) is not on your PATH; add it there." ;; esac
