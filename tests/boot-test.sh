#!/bin/sh
# Boots an appliance image in QEMU (UEFI) and waits for the web UI.
#   tests/boot-test.sh image.qcow2
set -eu
IMG=$1
qemu-img convert -O raw "$IMG" /tmp/boot.raw
truncate -s 8G /tmp/boot.raw
# Test copy only: send the firewall's and the Ckiiya services' output to the
# serial console, so a failure shows its reason in the CI log.
LOOP=$(sudo losetup -fP --show /tmp/boot.raw)
sudo udevadm settle
ROOTP=$(lsblk -lnpo NAME,FSTYPE,SIZE -b "$LOOP" | awk '$2=="ext4" {print $3, $1}' | sort -n | tail -1 | cut -d' ' -f2)
sudo mkdir -p /mnt/img && sudo mount "$ROOTP" /mnt/img
for u in nftables ckiiya-sbc ckiiya-sbc-opensips ckiiya-sbc-rtpengine; do
	sudo mkdir -p /mnt/img/etc/systemd/system/$u.service.d
	printf '[Service]\nStandardOutput=journal+console\nStandardError=journal+console\n' | sudo tee /mnt/img/etc/systemd/system/$u.service.d/zz-test.conf >/dev/null
done
# Known setup token so the test can create the admin (normally random).
printf 'Environment=SBC_SETUP_TOKEN=boot-test-token\n' | sudo tee -a /mnt/img/etc/systemd/system/ckiiya-sbc.service.d/zz-test.conf >/dev/null
sudo du -sh /mnt/img 2>/dev/null; sudo du -sh /mnt/img/usr /mnt/img/lib/modules /mnt/img/lib/firmware /mnt/img/boot /mnt/img/var 2>/dev/null || true
sudo du -xh --max-depth=4 /mnt/img/usr 2>/dev/null | sort -h | tail -30
echo '== largest packages'; sudo chroot /mnt/img dpkg-query -W -f='${Installed-Size}\t${Package}\n' | sort -n | tail -25
echo '== who needs python3 / perl'; sudo chroot /mnt/img dpkg-query -W -f='${Package}: ${Pre-Depends} ${Depends}\n' | grep -E '(python3|perl|libperl)' | grep -v '^\(perl\|python3\|libperl\|libpython\)' | cut -c1-220 || true
sudo umount /mnt/img && sudo losetup -d "$LOOP"
OVMF=/usr/share/OVMF/OVMF_CODE_4M.fd
[ -f "$OVMF" ] || OVMF=/usr/share/OVMF/OVMF_CODE.fd
cp /usr/share/OVMF/OVMF_VARS_4M.fd /tmp/vars.fd 2>/dev/null || cp /usr/share/OVMF/OVMF_VARS.fd /tmp/vars.fd
ACCEL=tcg
if [ -w /dev/kvm ] || sudo chmod 666 /dev/kvm 2>/dev/null; then ACCEL=kvm; fi
echo "booting with $ACCEL"
qemu-system-x86_64 -machine q35,accel=$ACCEL -m 2048 -smp 2 -nographic \
	-drive if=pflash,format=raw,readonly=on,file="$OVMF" -drive if=pflash,format=raw,file=/tmp/vars.fd \
	-drive file=/tmp/boot.raw,format=raw,if=virtio \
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
		curl -fsS -c /tmp/jar -H 'Content-Type: application/json' -d '{"username":"admin","password":"boot-test-123","token":"boot-test-token"}' $U/api/setup >/dev/null
		status=$(curl -fsS -b /tmp/jar $U/api/status)
		echo "$status" | head -c 600; echo
		rc=0
		echo "$status" | grep -q '"opensips_up":true' || { echo "OpenSIPS is not up"; rc=1; }
		echo "$status" | grep -q '"rtpengine_up":true' || { echo "rtpengine is not up"; rc=1; }
		curl -fsS -b /tmp/jar $U/api/updates | head -c 400; echo
		if grep -q "Failed to start" /tmp/console.log; then grep "Failed to start" /tmp/console.log; grep -i -B2 -A8 "nft\|nftables" /tmp/console.log | tail -40; echo "some units failed"; rc=1; fi
		[ $rc = 0 ] || tail -80 /tmp/console.log
		exit $rc
	fi
	sleep 5; i=$((i + 1))
done
echo "no answer after 10 minutes"; tail -100 /tmp/console.log; exit 1
