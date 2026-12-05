#!/usr/bin/env bash
# Builds the Ckiiya SBC appliance image.
#
#   sudo ./image/build.sh vm      # KVM, Proxmox, VMware, cloud  -> .qcow2
#   sudo ./image/build.sh metal   # physical servers, USB stick  -> .img.zst
#
# Needs mkosi 25, reprepro, qemu-img and zstd. The Ckiiya packages are taken from
# dist/debs/ (build them with `make debs`, which needs Docker).
set -euo pipefail
VARIANT=${1:-vm}
case "$VARIANT" in vm|metal) ;; *) echo "usage: $0 vm|metal"; exit 2 ;; esac
cd "$(dirname "$0")"
ROOT=$(cd .. && pwd)
VERSION=$(cat "$ROOT/VERSION")
DEBS="$ROOT/dist/debs"

ls "$DEBS"/ckiiya-sbc_*.deb >/dev/null 2>&1 || { echo "no packages in $DEBS; run 'make debs' first"; exit 1; }

echo "== Ckiiya SBC $VERSION, $VARIANT image"
rm -rf mkosi.packages mkosi.extra/var
mkdir -p mkosi.packages mkosi.extra/var/lib/ckiiya-sbc/updates/installed
cp "$DEBS"/*.deb mkosi.packages/
# Copies of the managed packages, for rolling back a failed update.
cp "$DEBS"/ckiiya-*.deb "$DEBS"/opensips*.deb mkosi.extra/var/lib/ckiiya-sbc/updates/installed/

mkosi --profile "$VARIANT" --image-version "$VERSION" --force build

cd build
NAME="ckiiya-sbc-${VERSION}-amd64-${VARIANT}"
RAW=$(ls -t ckiiya-sbc_"$VERSION"*.raw* | head -1)
case "$RAW" in *.zst) zstd -dc "$RAW" > "$NAME.raw" ;; *) mv "$RAW" "$NAME.raw" ;; esac
rm -f ckiiya-sbc_"$VERSION"*.raw*
if [ "$VARIANT" = vm ]; then
	qemu-img convert -O qcow2 -c "$NAME.raw" "$NAME.qcow2"
	rm -f "$NAME.raw"
else
	zstd -19 -T0 --rm -f "$NAME.raw" -o "$NAME.img.zst"
fi
[ -f ckiiya-sbc_"$VERSION".manifest ] && mv ckiiya-sbc_"$VERSION".manifest "$NAME.manifest.json"
ls -lh
