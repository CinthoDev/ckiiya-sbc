#!/usr/bin/env bash
# Builds the Ckiiya SBC appliance disk image (raw + qcow2).
#
#   sudo ./image/build.sh            # needs: mkosi >= 24, go, node, qemu-img
#
# Output: image/build/ckiiya-sbc-1.0.0-amd64.qcow2
set -euo pipefail
cd "$(dirname "$0")"
ROOT=$(cd .. && pwd)
VERSION=$(sed -n 's/^ImageVersion=//p' mkosi.conf)

echo "== building web UI and ckiiya-sbc $VERSION"
(cd "$ROOT/web" && npm ci --no-audit --no-fund && npm run build)
mkdir -p "$ROOT/control/internal/webui/dist"
cp -r "$ROOT/web/dist/." "$ROOT/control/internal/webui/dist/"
mkdir -p mkosi.extra/usr/local/bin
(cd "$ROOT/control" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags timetzdata -trimpath \
	-ldflags "-s -w -X main.version=$VERSION" -o "$OLDPWD/mkosi.extra/usr/local/bin/ckiiya-sbc" ./cmd/ckiiya-sbc)
mkdir -p mkosi.extra/usr/local/lib/ckiiya-sbc
install -m 0755 "$ROOT/opensips/supervise.sh" mkosi.extra/usr/local/lib/ckiiya-sbc/supervise-opensips.sh
install -m 0755 "$ROOT/rtpengine/supervise.sh" mkosi.extra/usr/local/lib/ckiiya-sbc/supervise-rtpengine.sh

echo "== fetching the OpenSIPS apt key"
curl -fsSL https://apt.opensips.org/opensips-org.gpg -o mkosi.sandbox/etc/apt/keyrings/opensips.gpg
# The image needs the repo too, for security updates of OpenSIPS.
mkdir -p mkosi.extra/etc/apt/sources.list.d mkosi.extra/etc/apt/keyrings
cp mkosi.sandbox/etc/apt/sources.list.d/opensips.sources mkosi.extra/etc/apt/sources.list.d/
cp mkosi.sandbox/etc/apt/keyrings/opensips.gpg mkosi.extra/etc/apt/keyrings/

echo "== building the image"
mkosi --force build
cd build
RAW="ckiiya-sbc-${VERSION}-amd64.raw"
zstd -dc "ckiiya-sbc_${VERSION}.raw.zst" > "$RAW" 2>/dev/null || true
if command -v qemu-img >/dev/null && [ -s "$RAW" ]; then
	qemu-img convert -O qcow2 -c "$RAW" "ckiiya-sbc-${VERSION}-amd64.qcow2"
	rm -f "$RAW"
fi
ls -lh
