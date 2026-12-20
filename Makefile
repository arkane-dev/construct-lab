# Wails v2 on Linux needs the webkit2_41 tag (Manjaro/Arch ship WebKitGTK 4.1, not 4.0).
# Always go through these targets so the tag is never forgotten.
WAILS ?= $(shell command -v wails 2>/dev/null || echo $(HOME)/go/bin/wails)
TAGS  := $(if $(filter Linux,$(shell uname -s)),-tags webkit2_41,)

.PHONY: dev build test bindings frontend windows windows-installer dist trackingd shared

# The Python code shared with the Zettelkasten. go:embed can't reach outside this folder, so
# each build copies it into the service's src/. The copy is in .gitignore: change it there.
SHARED := ../sharable_assets/python/src/cyberpunk_shared
shared:         ## sidecar/src/cyberpunk_shared, from sharable_assets
	@test -d $(SHARED) || { echo "$(SHARED) is missing: check out sharable_assets next to this repo"; exit 1; }
	@rm -rf sidecar/src/cyberpunk_shared && mkdir -p sidecar/src/cyberpunk_shared
	@cd $(SHARED) && find . -name '*.py' -not -path '*/__pycache__/*' | cpio -pdm --quiet $(CURDIR)/sidecar/src/cyberpunk_shared

# The tracking server that runs beside each job on a Slurm cluster. The app embeds it.
trackingd:      ## remote/trackingd-linux-{amd64,arm64}.gz
	@for a in amd64 arm64; do \
	  CGO_ENABLED=0 GOOS=linux GOARCH=$$a go build -trimpath -ldflags="-s -w" -o remote/trackingd-linux-$$a ./tracking/cmd/trackingd && \
	  gzip -9nf remote/trackingd-linux-$$a || exit 1; \
	done

dev: trackingd shared  ## live-reload desktop app (Go + Svelte)
	$(WAILS) dev $(TAGS)

build: trackingd shared  ## release binary in build/bin/
	$(WAILS) build $(TAGS) -clean

frontend:       ## build the SvelteKit frontend (Go embeds frontend/build)
	cd frontend && npm run build

bindings: frontend trackingd shared  ## regenerate frontend/src/lib/wailsjs after changing Go methods
	$(WAILS) generate module $(TAGS)

test: frontend trackingd shared  ## Go tests (need frontend/build to exist for go:embed)
	go vet ./... && go test ./...

# Cross-compiles from Linux: WebView2 is pure Go, no Windows toolchain needed.
# Targets need Windows 10/11 (WebView2 runtime ships with them).
windows: trackingd shared  ## build/bin/<app>.exe
	$(WAILS) build -platform windows/amd64

windows-installer: trackingd shared  ## NSIS installer in build/bin/ (needs makensis: sudo pacman -S nsis)
	$(WAILS) build -platform windows/amd64 -nsis

# Release archives (Linux + Windows) and SHA256SUMS in build/dist/. Sets the version first.
dist:           ## make dist VERSION=x.y.z
	@test -n "$(VERSION)" || { echo "usage: make dist VERSION=x.y.z"; exit 1; }
	scripts/dist.sh $(VERSION)

# macOS: Wails cannot cross-compile to Mac (needs Apple's SDK + toolchain).
# .github/workflows/macos.yml builds it on a Mac runner when a release is published.

