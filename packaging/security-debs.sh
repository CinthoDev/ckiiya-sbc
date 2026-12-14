#!/bin/sh
# Collects the Debian security updates for everything on the appliance.
# Runs in a debian:bookworm container with the repo at /src:
#
#   docker run --rm -v "$PWD:/src" -w /src debian:bookworm packaging/security-debs.sh
#
# Writes dist/security-debs/*.deb and packaging/security.lock (one
# "package version" per line). The lock changes whenever Debian publishes a
# security fix for a package we ship, which is how the watch workflow
# notices them.
set -eu
apt-get -qq update && apt-get -qq install -y --no-install-recommends ca-certificates >/dev/null
OUT=dist/security-debs
LOCK=packaging/security.lock
export DEBIAN_FRONTEND=noninteractive

pkgs=$(packaging/image-packages.sh | tr '\n' ' ')
local_debs=$(ls dist/debs/*.deb 2>/dev/null || true)

cat > /etc/apt/sources.list.d/debian.sources <<SRC
Types: deb
URIs: http://deb.debian.org/debian
Suites: bookworm bookworm-updates
Components: main non-free-firmware
Signed-By: /usr/share/keyrings/debian-archive-keyring.gpg

Types: deb
URIs: http://deb.debian.org/debian-security
Suites: bookworm-security
Components: main non-free-firmware
Signed-By: /usr/share/keyrings/debian-archive-keyring.gpg
SRC
rm -f /etc/apt/sources.list
apt-get -qq update

# security_set EXTRA...: "name=version" for every package the image would
# install (plus EXTRA .debs' dependencies) whose newest version comes from
# the security archive.
security_set() {
	# shellcheck disable=SC2086
	{ apt-get -s install --no-install-recommends $pkgs "$@" | sed -n 's/^Inst \([^ ]*\) .*(\([^ ]*\) .*/\1 \2/p'
	  apt-get -s dist-upgrade | sed -n 's/^Inst \([^ ]*\) .*(\([^ ]*\) .*/\1 \2/p'
	  dpkg-query -W -f='${Package} ${Version}\n'
	} | sed 's/:amd64 / /' | grep -v -E '^(ckiiya-|opensips)' | sort -s -u -k1,1 |
	while read -r name ver; do
		if apt-cache madison "$name" | awk -F'|' -v v="$ver" '{gsub(/ /,"",$2)} $2==v && $3 ~ /debian-security/ {f=1} END {exit !f}'; then
			echo "$name=$ver"
		fi
	done
}

# The lock only covers the image's own package list, so it does not depend
# on whether the Ckiiya packages were built in this run.
security_set | sed 's/=/ /' | sort > "$LOCK"
echo "security updates for the image: $(wc -l < "$LOCK") packages"

if [ "${LOCK_ONLY:-}" = 1 ]; then
	exit 0
fi
# shellcheck disable=SC2086
security_set $local_debs > /tmp/changed.txt
rm -rf "$OUT" && mkdir -p "$OUT"
if [ -s /tmp/changed.txt ]; then
	(cd "$OUT" && xargs apt-get download < /tmp/changed.txt)
fi
echo "downloaded $(wc -l < /tmp/changed.txt) security updates"
du -sh "$OUT"
