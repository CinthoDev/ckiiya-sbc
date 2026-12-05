#!/bin/sh
# Boots an appliance image in QEMU (UEFI) and waits for the web UI.
#   tests/boot-test.sh image.qcow2
set -eu
IMG=$1
cp "$IMG" /tmp/boot.qcow2
qemu-img resize /tmp/boot.qcow2 8G
OVMF=/usr/share/OVMF/OVMF_CODE_4M.fd
[ -f "$OVMF" ] || OVMF=/usr/share/OVMF/OVMF_CODE.fd
cp /usr/share/OVMF/OVMF_VARS_4M.fd /tmp/vars.fd 2>/dev/null || cp /usr/share/OVMF/OVMF_VARS.fd /tmp/vars.fd
ACCEL=tcg
if [ -w /dev/kvm ] || sudo chmod 666 /dev/kvm 2>/dev/null; then ACCEL=kvm; fi
echo "booting with $ACCEL"
qemu-system-x86_64 -machine q35,accel=$ACCEL -m 2048 -smp 2 -nographic \
	-drive if=pflash,format=raw,readonly=on,file="$OVMF" -drive if=pflash,format=raw,file=/tmp/vars.fd \
	-drive file=/tmp/boot.qcow2,if=virtio \
	-nic user,model=virtio-net-pci,hostfwd=tcp:127.0.0.1:18080-:8080 \
	> /tmp/console.log 2>&1 &
QPID=$!
trap 'kill $QPID 2>/dev/null || true' EXIT
i=0
while [ $i -lt 120 ]; do
	if curl -fsS http://127.0.0.1:18080/api/health 2>/dev/null; then
		echo; echo "web UI answered after $((i * 5)) s"
		sleep 20
		grep -E "Started|Failed|ckiiya" /tmp/console.log | tail -40
		if grep -q "Failed to start" /tmp/console.log; then grep "Failed to start" /tmp/console.log; echo "some units failed"; exit 1; fi
		exit 0
	fi
	sleep 5; i=$((i + 1))
done
echo "no answer after 10 minutes"; tail -100 /tmp/console.log; exit 1
