#!/bin/sh
# Exercises the updater inside a Debian bookworm container (no systemd, so
# service restarts and health checks are skipped or simulated).
#   docker run --rm -v "$PWD:/src" -w /src debian:bookworm tests/update-test.sh
set -eu
export DEBIAN_FRONTEND=noninteractive
pass() { echo "  PASS  $*"; }
fail() { echo "  FAIL  $*"; exit 1; }

echo "== install the packages"
apt-get -qq update
apt-get -qq install -y --no-install-recommends ./dist/debs/*.deb >/dev/null
ckiiya-sbc -version
V0=$(dpkg-query -W -f='${Version}' ckiiya-sbc)
mkdir -p /var/lib/ckiiya-sbc/updates/installed
cp dist/debs/ckiiya-*.deb dist/debs/opensips*.deb /var/lib/ckiiya-sbc/updates/installed/

echo "== signing keys"
KEYS=$(ckiiya-sbc update keygen)
export CKIIYA_UPDATE_KEY=$(echo "$KEYS" | sed -n 2p)
echo "$KEYS" | sed -n 5p > /usr/share/ckiiya-sbc/update-keys/test.pub
OTHER=$(ckiiya-sbc update keygen | sed -n 2p)

# bump DEB VERSION OUTDIR: repackages DEB with a new version.
bump() {
	rm -rf /tmp/re && dpkg-deb -R "$1" /tmp/re
	sed -i "s/^Version: .*/Version: $2/" /tmp/re/DEBIAN/control
	dpkg-deb --root-owner-group -b /tmp/re "$3/ckiiya-sbc_$2_amd64.deb" >/dev/null
}
mkdir -p /tmp/u1 /tmp/u2
bump dist/debs/ckiiya-sbc_*.deb 99.0.1 /tmp/u1
bump dist/debs/ckiiya-sbc_*.deb 99.0.2 /tmp/u2

echo "== a signed update installs"
ckiiya-sbc update build -o /tmp/u1.update -version 99.0.1 /tmp/u1/*.deb
ckiiya-sbc update verify /tmp/u1.update
ckiiya-sbc update apply -no-services /tmp/u1.update
[ "$(dpkg-query -W -f='${Version}' ckiiya-sbc)" = 99.0.1 ] && pass "upgraded $V0 -> 99.0.1" || fail "not upgraded"
ls /var/lib/ckiiya-sbc/updates/installed/ckiiya-sbc_99.0.1_amd64.deb >/dev/null && pass "kept for rollback" || fail "rollback copy missing"

echo "== applying it again changes nothing"
ckiiya-sbc update apply -no-services /tmp/u1.update | grep -q "Already up to date" && pass "idempotent" || fail "reinstalled"

echo "== a file signed with another key is refused"
CKIIYA_UPDATE_KEY=$OTHER ckiiya-sbc update build -o /tmp/bad.update -version 99.0.2 /tmp/u2/*.deb
if ckiiya-sbc update apply -no-services /tmp/bad.update 2>/tmp/err; then fail "accepted"; fi
grep -q "signature" /tmp/err && pass "refused: $(cat /tmp/err)" || fail "wrong error: $(cat /tmp/err)"
[ "$(dpkg-query -W -f='${Version}' ckiiya-sbc)" = 99.0.1 ] && pass "nothing installed" || fail "version changed"

echo "== a failed health check rolls back"
ckiiya-sbc update build -o /tmp/u2.update -version 99.0.2 /tmp/u2/*.deb
if ckiiya-sbc update apply -no-services -fail-health /tmp/u2.update; then fail "reported success"; fi
[ "$(ckiiya-sbc update status | head -1 | cut -d' ' -f1)" = rolled_back ] && pass "status: rolled_back" || fail "status: $(ckiiya-sbc update status | head -1)"
[ "$(dpkg-query -W -f='${Version}' ckiiya-sbc)" = 99.0.1 ] && pass "back on 99.0.1" || fail "now $(dpkg-query -W -f='${Version}' ckiiya-sbc)"

echo "== the queued-request path works"
cp /tmp/u2.update /var/lib/ckiiya-sbc/updates/inbox/x.update
touch /var/lib/ckiiya-sbc/updates/request
ckiiya-sbc update run-request -no-services
[ "$(dpkg-query -W -f='${Version}' ckiiya-sbc)" = 99.0.2 ] && pass "installed from inbox" || fail "inbox not processed"
[ ! -e /var/lib/ckiiya-sbc/updates/request ] && [ -z "$(ls /var/lib/ckiiya-sbc/updates/inbox)" ] && pass "inbox cleaned" || fail "inbox left over"
echo "all update tests passed"
