GO ?= go
MYGO ?= $(GO) tool mygo

.PHONY: all test vet fmt build agent server server-linux service probe client cross run mac-dev mac-dev-open mac-dev-run

all: test vet build client

build: server agent service probe

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

fmt:
	$(GO) fmt ./cmd ./internal

server:
	$(GO) build -o dist/deskpeer-server-windows-amd64.exe ./cmd/deskpeer-server

server-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags "-s -w" -o dist/deskpeer-server-linux-amd64 ./cmd/deskpeer-server

service:
	$(GO) build -trimpath -ldflags "-s -w" -o dist/deskpeer-service-windows-amd64.exe ./cmd/deskpeer-service

probe:
	$(GO) build -trimpath -ldflags "-s -w" -o dist/deskpeer-probe-windows-amd64.exe ./cmd/deskpeer-probe

agent:
	$(GO) build -o dist/deskpeer-agent-windows-amd64.exe ./cmd/deskpeer-agent

client:
	$(MYGO) build -skip-installer

mac-dev:
	@set -e; \
	identity="$${MAC_SIGNING_IDENTITY:-}"; \
	if [ -z "$$identity" ]; then identity="$$(security find-identity -p codesigning | awk -F'"' '/DeskPeer Self-Signed/{print $$2; exit}')"; fi; \
	if [ -z "$$identity" ]; then identity="$$(security find-identity -p codesigning | awk -F'"' '/GoNavi Dev Signing/{print $$2; exit}')"; fi; \
	if [ -z "$$identity" ]; then echo "No macOS code signing identity; ad-hoc signing changes the TCC identity on every build." >&2; exit 1; fi; \
	case "$$identity" in "-") echo "Ad-hoc signing is not allowed here." >&2; exit 1;; esac; \
	MACOSX_DEPLOYMENT_TARGET=13.0 CGO_ENABLED=1 CGO_CFLAGS="-O2 -g -mmacosx-version-min=13.0" CGO_LDFLAGS="-mmacosx-version-min=13.0" $(MYGO) build -platform darwin/arm64,darwin/amd64 -skip-dmg -sign "$$identity"; \
	for arch in arm64 amd64; do \
		app="build/darwin-$$arch/DeskPeer.app"; \
		if [ ! -d "$$app" ]; then echo "macOS $$arch app bundle was not produced." >&2; exit 1; fi; \
		if [ -e "$$app/Contents/Resources/DeskPeerAgent.app" ]; then echo "Unexpected retired DeskPeerAgent.app in $$app" >&2; exit 1; fi; \
		codesign --verify --deep --strict "$$app" >/dev/null; \
		signature="$$(codesign -dv --verbose=4 "$$app" 2>&1)"; \
		case "$$signature" in *"Authority="*) ;; *) echo "Refusing an unsigned macOS build: $$app" >&2; exit 1;; esac; \
		requirement="$$(codesign -d -r- "$$app" 2>&1)"; \
		case "$$requirement" in *cdhash*) echo "Refusing a macOS build whose TCC identity is CDHash-only: $$app" >&2; exit 1;; esac; \
	done

mac-dev-open: mac-dev
	@set -e; \
	case "$$(uname -m)" in \
		arm64) app="build/darwin-arm64/DeskPeer.app" ;; \
		x86_64) app="build/darwin-amd64/DeskPeer.app" ;; \
		*) echo "Unsupported macOS architecture: $$(uname -m)" >&2; exit 1 ;; \
	esac; \
	open -n "$$app"

mac-dev-run:
	@set -e; \
	identity="$${MAC_SIGNING_IDENTITY:-}"; \
	if [ -z "$$identity" ]; then identity="$$(security find-identity -p codesigning | awk -F'"' '/DeskPeer Self-Signed/{print $$2; exit}')"; fi; \
	if [ -z "$$identity" ]; then identity="$$(security find-identity -p codesigning | awk -F'"' '/GoNavi Dev Signing/{print $$2; exit}')"; fi; \
	if [ -z "$$identity" ]; then echo "No macOS code signing identity; ad-hoc signing changes the TCC identity on every reload." >&2; exit 1; fi; \
	case "$$identity" in "-") echo "Ad-hoc signing is not allowed here." >&2; exit 1;; esac; \
	go run ./cmd/deskpeer-buildprep; \
	MACOSX_DEPLOYMENT_TARGET=13.0 CGO_ENABLED=1 CGO_CFLAGS="-O2 -g -mmacosx-version-min=13.0" CGO_LDFLAGS="-mmacosx-version-min=13.0" $(MYGO) dev -sign "$$identity"

cross:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -o dist/deskpeer-agent-linux-amd64 ./cmd/deskpeer-agent
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 $(GO) build -o dist/deskpeer-agent-darwin-amd64 ./cmd/deskpeer-agent
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 $(GO) build -o dist/deskpeer-agent-darwin-arm64 ./cmd/deskpeer-agent

run:
	$(GO) run ./cmd/deskpeer-server serve
