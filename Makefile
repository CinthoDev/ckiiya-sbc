.PHONY: all ui sbcd test up down e2e image

all: sbcd

ui:
	cd web && npm ci --no-audit --no-fund && npm run build
	mkdir -p sbcd/internal/webui/dist && cp -r web/dist/. sbcd/internal/webui/dist/

sbcd: ui
	cd sbcd && CGO_ENABLED=0 go build -tags timetzdata -trimpath -o ../bin/sbcd ./cmd/sbcd

test:
	cd sbcd && go vet ./... && go test ./...

up:
	docker compose up -d --build

down:
	docker compose down

# Needs a running stack: make up, then SBC_IP=<host ip> ADMIN_PASSWORD=... make e2e
e2e:
	tests/e2e.sh

image:
	sudo ./image/build.sh
