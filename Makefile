.PHONY: all ui ckiiya-sbc test up down e2e image

all: ckiiya-sbc

ui:
	cd web && npm ci --no-audit --no-fund && npm run build
	mkdir -p control/internal/webui/dist && cp -r web/dist/. control/internal/webui/dist/

ckiiya-sbc: ui
	cd control && CGO_ENABLED=0 go build -tags timetzdata -trimpath -o ../bin/ckiiya-sbc ./cmd/ckiiya-sbc

test:
	cd control && go vet ./... && go test ./...

up:
	docker compose up -d --build

down:
	docker compose down

# Needs a running stack: make up, then SBC_IP=<host ip> ADMIN_PASSWORD=... make e2e
e2e:
	tests/e2e.sh

image:
	sudo ./image/build.sh
