#!/bin/sh
# Boots an appliance image in QEMU (UEFI), waits for the web UI, and checks
# the first-boot login path: SSH keys handed over on a NoCloud drive and as a
# systemd credential (SMBIOS) both log in as root, passwords do not.
#   tests/boot-test.sh image.qcow2
set -eu
IMG=$1
# Two keys, one per way of handing them to the VM.
rm -f /tmp/bootkey-drive /tmp/bootkey-drive.pub /tmp/bootkey-cred /tmp/bootkey-cred.pub
ssh-keygen -q -t ed25519 -N '' -C boot-test-drive -f /tmp/bootkey-drive
ssh-keygen -q -t ed25519 -N '' -C boot-test-cred -f /tmp/bootkey-cred
rm -f /tmp/cidata.img && truncate -s 4M /tmp/cidata.img && mkfs.vfat -n CIDATA /tmp/cidata.img >/dev/null
sudo mkdir -p /mnt/cidata && sudo mount -o loop /tmp/cidata.img /mnt/cidata
printf 'instance-id: boot-test\n' | sudo tee /mnt/cidata/meta-data >/dev/null
printf '#cloud-config\nssh_authorized_keys:\n  - %s\n' "$(cat /tmp/bootkey-drive.pub)" | sudo tee /mnt/cidata/user-data >/dev/null
sudo umount /mnt/cidata
CRED=$(base64 -w0 /tmp/bootkey-cred.pub)
qemu-img convert -O raw "$IMG" /tmp/boot.raw
truncate -s 8G /tmp/boot.raw
# Test copy only: send the firewall's and the Ckiiya services' output to the
# serial console, so a failure shows its reason in the CI log.
LOOP=$(sudo losetup -fP --show /tmp/boot.raw)
sudo udevadm settle
ROOTP=$(lsblk -lnpo NAME,FSTYPE,SIZE -b "$LOOP" | awk '$2=="ext4" {print $3, $1}' | sort -n | tail -1 | cut -d' ' -f2)
sudo mkdir -p /mnt/img && sudo mount "$ROOTP" /mnt/img
for u in nftables ckiiya-sbc ckiiya-sbc-opensips ckiiya-sbc-rtpengine ckiiya-sbc-provision; do
	sudo mkdir -p /mnt/img/etc/systemd/system/$u.service.d
	printf '[Service]\nStandardOutput=journal+console\nStandardError=journal+console\n' | sudo tee /mnt/img/etc/systemd/system/$u.service.d/zz-test.conf >/dev/null
done
sudo du -sh /mnt/img 2>/dev/null; sudo du -sh /mnt/img/usr /mnt/img/lib/modules /mnt/img/lib/firmware /mnt/img/boot /mnt/img/var 2>/dev/null || true
sudo du -xh --max-depth=4 /mnt/img/usr 2>/dev/null | sort -h | tail -30
echo '== largest packages'; sudo chroot /mnt/img dpkg-query -W -f='${Installed-Size}\t${Package}\n' | sort -n | tail -25
echo '== who needs python3 / perl'; sudo chroot /mnt/img dpkg-query -W -f='${Package}: ${Pre-Depends} ${Depends}\n' | grep -E '(python3|perl|libperl)' | grep -v '^\(perl\|python3\|libperl\|libpython\)' | cut -c1-220 || true
sudo umount /mnt/img && sudo losetup -d "$LOOP"
# An untouched copy for the console setup test (tests/console-setup-test.sh).
cp --sparse=always /tmp/boot.raw /tmp/boot-console.raw
OVMF=/usr/share/OVMF/OVMF_CODE_4M.fd
[ -f "$OVMF" ] || OVMF=/usr/share/OVMF/OVMF_CODE.fd
cp /usr/share/OVMF/OVMF_VARS_4M.fd /tmp/vars.fd 2>/dev/null || cp /usr/share/OVMF/OVMF_VARS.fd /tmp/vars.fd
ACCEL=tcg
if [ -w /dev/kvm ] || sudo chmod 666 /dev/kvm 2>/dev/null; then ACCEL=kvm; fi
echo "booting with $ACCEL"
qemu-system-x86_64 -machine q35,accel=$ACCEL -m 2048 -smp 2 -nographic \
	-drive if=pflash,format=raw,readonly=on,file="$OVMF" -drive if=pflash,format=raw,file=/tmp/vars.fd \
	-drive file=/tmp/boot.raw,format=raw,if=virtio \
	-drive file=/tmp/cidata.img,format=raw,if=virtio,readonly=on \
	-smbios "type=11,value=io.systemd.credential.binary:ssh.authorized_keys.root=$CRED" \
	-nic user,model=virtio-net-pci,hostfwd=tcp:127.0.0.1:18080-:8080,hostfwd=tcp:127.0.0.1:12222-:22 \
	> /tmp/console.log 2>&1 &
QPID=$!
trap 'kill $QPID 2>/dev/null || true' EXIT
i=0
while [ $i -lt 120 ]; do
	if curl -fsS http://127.0.0.1:18080/api/health 2>/dev/null; then
		echo; echo "web UI answered after $((i * 5)) s"
		sleep 30
		U=http://127.0.0.1:18080
		rc=0
		SSH="ssh -p 12222 -o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=10 -o IdentitiesOnly=yes"
		for k in drive cred; do
			if out=$($SSH -i /tmp/bootkey-$k root@127.0.0.1 'id -un; ls /etc/ssh/ssh_host_*_key.pub | wc -l; test -e /var/lib/ckiiya-sbc-image/console-setup-done && echo console-setup-skipped' 2>&1) \
				&& echo "$out" | grep -qx root && echo "$out" | grep -qx console-setup-skipped; then
				echo "SSH login as root with the $k key: ok"
			else
				echo "SSH login as root with the $k key failed: $out"; rc=1
			fi
		done
		if $SSH -o PreferredAuthentications=password,keyboard-interactive -o PubkeyAuthentication=no root@127.0.0.1 true 2>/dev/null; then
			echo "SSH accepted a login without a key"; rc=1
		fi
		# The image is copied onto an 8 GB disk; first boot must grow the root
		# file system to fill it.
		size=$($SSH -i /tmp/bootkey-cred root@127.0.0.1 "df -BG --output=size / | tail -1 | tr -dc 0-9" 2>/dev/null || echo 0)
		if [ "${size:-0}" -ge 6 ]; then echo "root file system grew to ${size} GB: ok"; else
			echo "root file system is ${size} GB, not grown"; rc=1
			$SSH -i /tmp/bootkey-cred root@127.0.0.1 'lsblk; systemctl status systemd-repart --no-pager; journalctl -b -u systemd-repart -u systemd-growfs-root --no-pager | tail -20' 2>&1 | tail -40
		fi
		# The web UI's first admin needs the one-time setup token, read over SSH.
		TOKEN=$($SSH -i /tmp/bootkey-drive root@127.0.0.1 'cat /var/lib/ckiiya-sbc/setup-token 2>/dev/null' || true)
		curl -fsS -c /tmp/jar -H 'Content-Type: application/json' \
			-d "{\"username\":\"admin\",\"password\":\"boot-test-123\",\"token\":\"$TOKEN\"}" $U/api/setup >/dev/null
		status=$(curl -fsS -b /tmp/jar $U/api/status)
		echo "$status" | head -c 600; echo
		echo "$status" | grep -q '"opensips_up":true' || { echo "OpenSIPS is not up"; rc=1; }
		echo "$status" | grep -q '"rtpengine_up":true' || { echo "rtpengine is not up"; rc=1; }
		curl -fsS -b /tmp/jar $U/api/updates | head -c 400; echo
		if grep -q "Failed to start" /tmp/console.log; then grep "Failed to start" /tmp/console.log; grep -i -B2 -A8 "nft\|nftables" /tmp/console.log | tail -40; echo "some units failed"; rc=1; fi
		[ $rc = 0 ] || { tail -80 /tmp/console.log; exit $rc; }
		kill $QPID; wait $QPID 2>/dev/null || true
		exec "$(dirname "$0")/console-setup-test.sh" /tmp/boot-console.raw
	fi
	sleep 5; i=$((i + 1))
done
echo "no answer after 10 minutes"; tail -100 /tmp/console.log; exit 1
