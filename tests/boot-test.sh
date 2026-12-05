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
		sleep 30
		U=http://127.0.0.1:18080
		curl -fsS -c /tmp/jar -H 'Content-Type: application/json' -d '{"username":"admin","password":"boot-test-123"}' $U/api/setup >/dev/null
		status=$(curl -fsS -b /tmp/jar $U/api/status)
		echo "$status" | head -c 600; echo
		rc=0
		echo "$status" | grep -q '"opensips_up":true' || { echo "OpenSIPS is not up"; rc=1; }
		echo "$status" | grep -q '"rtpengine_up":true' || { echo "rtpengine is not up"; rc=1; }
		curl -fsS -b /tmp/jar $U/api/updates | head -c 400; echo
		if grep -q "Failed to start" /tmp/console.log; then grep "Failed to start" /tmp/console.log; echo "some units failed"; rc=1; fi
		[ $rc = 0 ] || tail -80 /tmp/console.log
		exit $rc
	fi
	sleep 5; i=$((i + 1))
done
echo "no answer after 10 minutes"; tail -100 /tmp/console.log; exit 1
