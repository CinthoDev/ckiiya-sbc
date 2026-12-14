.PHONY: all ui ckiiya-sbc test up down e2e debs security-debs bundle image-vm image-metal

VERSION := $(shell cat VERSION)
BUILDX  := docker buildx build -f packaging/Dockerfile

all: ckiiya-sbc

ui:
	cd web && npm ci --no-audit --no-fund && npm run build
	mkdir -p control/internal/webui/dist && cp -r web/dist/. control/internal/webui/dist/

ckiiya-sbc: ui
	cd control && CGO_ENABLED=0 go build -tags timetzdata -trimpath -ldflags "-X main.version=$(VERSION)" -o ../bin/ckiiya-sbc ./cmd/ckiiya-sbc

test:
	cd control && go vet ./... && go test ./...

up:
	docker compose up -d --build

down:
	docker compose down

# Needs a running stack: make up, then SBC_IP=<host ip> ADMIN_PASSWORD=... make e2e
e2e:
	tests/e2e.sh

# Debian packages: voice-only FFmpeg, rtpengine, OpenSIPS and ckiiya-sbc.
debs:
	$(BUILDX) --target debs --output type=local,dest=dist/debs .

# Debian security updates for everything on the appliance (needs dist/debs).
security-debs:
	docker run --rm -v "$(CURDIR):/src" -w /src debian:bookworm packaging/security-debs.sh

# Signed update file; the signing key is read from $$CKIIYA_UPDATE_KEY.
bundle: ckiiya-sbc
	bin/ckiiya-sbc update build -o dist/ckiiya-sbc-$(VERSION)-amd64.update -version $(VERSION) dist/debs/*.deb $(wildcard dist/security-debs/*.deb)

image-vm:
	sudo ./image/build.sh vm

image-metal:
	sudo ./image/build.sh metal
