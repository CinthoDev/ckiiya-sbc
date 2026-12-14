#!/bin/sh
# Tests the appliance's first-boot login path without booting anything:
# image/.../provision (keys and password hashes from the VM host) and
# image/.../first-boot-console (console setup). Needs ssh-keygen.
#   tests/provision-test.sh
set -eu
HERE=$(cd "$(dirname "$0")/.." && pwd)
LIB=$HERE/image/mkosi.extra/usr/lib/ckiiya-sbc-image
T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT
fail() { echo "FAIL: $*"; exit 1; }

for k in a b c; do ssh-keygen -q -t ed25519 -N '' -C "key-$k" -f "$T/$k"; done
A=$(cat "$T/a.pub"); B=$(cat "$T/b.pub"); C=$(cat "$T/c.pub")
# shellcheck disable=SC2016 # a literal crypt(3) hash
HASH='$y$j9T$abcdefghijklmnopqrstu.$0123456789012345678901234567890123456789012'

reset() {
	rm -rf "$T/state" "$T/ssh" "$T/drives" "$T/creds" "$T/out"
	mkdir -p "$T/state" "$T/drives" "$T/creds" "$T/out"
}
prov() {
	CKIIYA_TEST=$T/out CKIIYA_IMAGE_STATE=$T/state CKIIYA_ROOT_SSH=$T/ssh \
		CKIIYA_DRIVE_DIR=$T/drives CREDENTIALS_DIRECTORY=$T/creds sh "$LIB/provision"
}
keys() { cat "$T/ssh/authorized_keys" 2>/dev/null || true; }

echo "== nothing provided: console setup stays on"
reset; prov
[ ! -e "$T/state/console-setup-done" ] || fail "done flag set without input"
[ ! -e "$T/ssh/authorized_keys" ] || fail "authorized_keys created without input"

echo "== NoCloud drive (Proxmox style user-data), key + crypt hash"
reset; mkdir -p "$T/drives/cidata"
cat > "$T/drives/cidata/user-data" <<EOF
#cloud-config
hostname: sbc1
user: root
password: '$HASH'
chpasswd:
  expire: False
ssh_authorized_keys:
  - $A
  - "$B"
  - not-a-key at all
EOF
printf 'instance-id: abc\n' > "$T/drives/cidata/meta-data"
prov
keys | grep -qxF "$A" || fail "key a missing"
keys | grep -qxF "$B" || fail "key b missing (quoted)"
keys | grep -q 'not-a-key' && fail "invalid line added"
[ "$(cat "$T/out/root-hash")" = "$HASH" ] || fail "hash not applied"
[ -e "$T/state/console-setup-done" ] || fail "done flag missing"
[ "$(stat -c %a "$T/ssh/authorized_keys")" = 600 ] || fail "authorized_keys mode"

echo "== same input again: nothing re-added after the operator removed a key"
grep -vxF "$B" "$T/ssh/authorized_keys" > "$T/ak" && cat "$T/ak" > "$T/ssh/authorized_keys"
prov
keys | grep -qxF "$B" && fail "removed key came back"

echo "== plain-text password is ignored"
reset; mkdir -p "$T/drives/cidata"
printf '#cloud-config\npassword: hunter2hunter2\n' > "$T/drives/cidata/user-data"
prov
[ ! -e "$T/out/root-hash" ] || fail "plain password applied"
[ ! -e "$T/state/console-setup-done" ] || fail "done flag set for ignored input"

echo "== OpenStack config drive"
reset; mkdir -p "$T/drives/config-2/openstack/latest"
printf '{"uuid": "x", "public_keys": {"k": "%s\\n"}}\n' "$C" > "$T/drives/config-2/openstack/latest/meta_data.json"
prov
keys | grep -qxF "$C" || fail "config-2 key missing"

echo "== systemd credentials, merged with an existing file"
reset; mkdir -p "$T/ssh"; echo "$A" > "$T/ssh/authorized_keys"
printf '%s\n%s\n' "$A" "$B" > "$T/creds/ssh.authorized_keys.root"
echo "$HASH" > "$T/creds/passwd.hashed-password.root"
prov
[ "$(keys | grep -cxF "$A")" = 1 ] || fail "duplicate key"
keys | grep -qxF "$B" || fail "credential key missing"
[ -e "$T/out/root-hash" ] || fail "credential hash not applied"

echo "== a hash never overrides a password chosen on the console"
reset; touch "$T/state/console-setup-done"
echo "$HASH" > "$T/creds/passwd.hashed-password.root"
prov
[ ! -e "$T/out/root-hash" ] || fail "hash overrode an existing password"

echo "== console setup: short password, mismatch, then a key"
reset
cat > "$T/chpasswd" <<EOF
#!/bin/sh
cat > "$T/out/chpasswd"
EOF
chmod +x "$T/chpasswd"
printf '%s\n' "token-123" > "$T/token"
printf '\nshort\nshort\nlong-enough-pw\ndifferent-pw!!\nlong-enough-pw\nlong-enough-pw\nnot a key\n%s\n\n' "$A" |
	CKIIYA_TEST=1 CKIIYA_IMAGE_STATE=$T/state CKIIYA_ROOT_SSH=$T/ssh CKIIYA_LOCK=$T/lock \
		CKIIYA_TOKEN_FILE=$T/token CKIIYA_CHPASSWD=$T/chpasswd \
		sh "$LIB/first-boot-console" echo LOGIN-PROMPT > "$T/out/console" 2>&1
grep -q 'Too short' "$T/out/console" || fail "short password accepted"
grep -q 'differ' "$T/out/console" || fail "mismatch not caught"
[ "$(cat "$T/out/chpasswd")" = "root:long-enough-pw" ] || fail "chpasswd input: $(cat "$T/out/chpasswd")"
grep -q 'No valid SSH public key' "$T/out/console" || fail "bad key accepted"
keys | grep -qxF "$A" || fail "console key missing"
grep -q 'token-123' "$T/out/console" || fail "setup token not shown"
tail -n1 "$T/out/console" | grep -q 'LOGIN-PROMPT' || fail "login prompt not started"
[ -e "$T/state/console-setup-done" ] || fail "done flag missing"

echo "== console after setup goes straight to the login prompt"
out=$(CKIIYA_IMAGE_STATE=$T/state sh "$LIB/first-boot-console" echo LOGIN-PROMPT </dev/null)
[ "$out" = LOGIN-PROMPT ] || fail "setup ran twice: $out"

echo "all provisioning tests passed"
