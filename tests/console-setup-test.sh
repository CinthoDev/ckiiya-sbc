#!/bin/sh
# Boots a fresh appliance image with nothing provided by the host and walks
# through the first-boot console setup on the serial console: choose the root
# password, paste an SSH key, see the setup token, then log in on the console
# with the password and over SSH with the key. SSH must refuse passwords.
#   tests/console-setup-test.sh image.raw    (called by tests/boot-test.sh)
set -eu
IMG=$1
PW='console-test-pw-123'
rm -f /tmp/conkey /tmp/conkey.pub /tmp/ser.in /tmp/ser.out /tmp/console-setup.log
ssh-keygen -q -t ed25519 -N '' -C console-test -f /tmp/conkey
mkfifo /tmp/ser.in /tmp/ser.out

OVMF=/usr/share/OVMF/OVMF_CODE_4M.fd
[ -f "$OVMF" ] || OVMF=/usr/share/OVMF/OVMF_CODE.fd
cp /usr/share/OVMF/OVMF_VARS_4M.fd /tmp/vars2.fd 2>/dev/null || cp /usr/share/OVMF/OVMF_VARS.fd /tmp/vars2.fd
ACCEL=tcg
[ -w /dev/kvm ] && ACCEL=kvm
qemu-system-x86_64 -machine q35,accel=$ACCEL -m 2048 -smp 2 -display none \
	-drive if=pflash,format=raw,readonly=on,file="$OVMF" -drive if=pflash,format=raw,file=/tmp/vars2.fd \
	-drive file="$IMG",format=raw,if=virtio \
	-chardev pipe,id=s0,path=/tmp/ser -serial chardev:s0 \
	-nic user,model=virtio-net-pci,hostfwd=tcp:127.0.0.1:12223-:22 &
QPID=$!
cat /tmp/ser.out > /tmp/console-setup.log &
CPID=$!
exec 7>/tmp/ser.in
trap 'kill $QPID $CPID 2>/dev/null || true' EXIT

# wait_for PATTERN [COUNT] [SECONDS]: until PATTERN has appeared COUNT times.
wait_for() {
	n=0
	while c=$(grep -c -- "$1" /tmp/console-setup.log 2>/dev/null || true); [ "${c:-0}" -lt "${2:-1}" ]; do
		n=$((n + 1))
		if [ $n -gt "${3:-300}" ]; then
			echo "console: no \"$1\" after ${3:-300} s"; tail -c 3000 /tmp/console-setup.log; exit 1
		fi
		sleep 1
	done
}
send() { sleep 1; printf '%s\r' "$1" >&7; }

wait_for 'Press Enter on this console' 1 600
echo "console: setup offered"
send ''
wait_for '  Password: '
send 'short'
wait_for '  Again: '
send 'short'
wait_for 'Too short'
wait_for '  Password: ' 2
send "$PW"
wait_for '  Again: ' 2
send "$PW"
wait_for 'Password set'
wait_for '  Key: '
send "$(cat /tmp/conkey.pub)"
wait_for 'Added: '
wait_for 'Press Enter to continue' 1 120
grep -A3 'setup token' /tmp/console-setup.log | grep -qE '^ +[0-9a-f]{16,}' || { echo "console: setup token not shown"; exit 1; }
grep -q 'ED25519' /tmp/console-setup.log || { echo "console: host key fingerprints not shown"; exit 1; }
echo "console: password set, key added, token and host keys shown"
send ''
wait_for 'login: '
send root
wait_for 'Password: ' 3
send "$PW"
sleep 3
# shellcheck disable=SC2016 # expanded on the appliance
send 'echo CONSOLE-$(id -un)-OK'
wait_for 'CONSOLE-root-OK' 1 60
echo "console: root logs in with the new password"

SSH="ssh -p 12223 -o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=10 -o IdentitiesOnly=yes"
$SSH -i /tmp/conkey root@127.0.0.1 true || { echo "SSH with the key added on the console failed"; exit 1; }
echo "ssh: key from the console setup works"
if command -v sshpass >/dev/null; then
	if sshpass -p "$PW" ssh -p 12223 -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null \
		-o PubkeyAuthentication=no root@127.0.0.1 true 2>/dev/null; then
		echo "SSH accepted the root password"; exit 1
	fi
	echo "ssh: password refused"
fi
echo "console setup test passed"
