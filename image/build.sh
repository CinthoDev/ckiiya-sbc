#!/usr/bin/env bash
# Builds the OpenSBC appliance disk image (raw + qcow2).
#
#   sudo ./image/build.sh            # needs: mkosi >= 24, go, node, qemu-img
#
# Output: image/build/opensbc_1.0.0.raw.zst and opensbc_1.0.0.qcow2
set -euo pipefail
cd "$(dirname "$0")"
ROOT=$(cd .. && pwd)
VERSION=$(sed -n 's/^ImageVersion=//p' mkosi.conf)

echo "== building web UI and sbcd $VERSION"
(cd "$ROOT/web" && npm ci --no-audit --no-fund && npm run build)
mkdir -p "$ROOT/sbcd/internal/webui/dist"
cp -r "$ROOT/web/dist/." "$ROOT/sbcd/internal/webui/dist/"
mkdir -p mkosi.extra/usr/local/bin
(cd "$ROOT/sbcd" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags timetzdata -trimpath \
	-ldflags "-s -w -X main.version=$VERSION" -o "$OLDPWD/mkosi.extra/usr/local/bin/sbcd" ./cmd/sbcd)
mkdir -p mkosi.extra/usr/local/lib/opensbc
install -m 0755 "$ROOT/opensips/supervise.sh" mkosi.extra/usr/local/lib/opensbc/supervise-opensips.sh
install -m 0755 "$ROOT/rtpengine/supervise.sh" mkosi.extra/usr/local/lib/opensbc/supervise-rtpengine.sh

echo "== fetching the OpenSIPS apt key"
curl -fsSL https://apt.opensips.org/opensips-org.gpg -o mkosi.sandbox/etc/apt/keyrings/opensips.gpg
# The image needs the repo too, for security updates of OpenSIPS.
mkdir -p mkosi.extra/etc/apt/sources.list.d mkosi.extra/etc/apt/keyrings
cp mkosi.sandbox/etc/apt/sources.list.d/opensips.sources mkosi.extra/etc/apt/sources.list.d/
cp mkosi.sandbox/etc/apt/keyrings/opensips.gpg mkosi.extra/etc/apt/keyrings/

echo "== building the image"
mkosi --force build
cd build
zstd -dc "opensbc_${VERSION}.raw.zst" > "opensbc_${VERSION}.raw" 2>/dev/null || true
if command -v qemu-img >/dev/null && [ -f "opensbc_${VERSION}.raw" ]; then
	qemu-img convert -O qcow2 -c "opensbc_${VERSION}.raw" "opensbc_${VERSION}.qcow2"
	rm -f "opensbc_${VERSION}.raw"
fi
ls -lh
