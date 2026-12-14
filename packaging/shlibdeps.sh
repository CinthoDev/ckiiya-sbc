#!/bin/sh
# shlibdeps.sh FILE...: prints a Depends list for the shared libraries the
# given binaries use, skipping libraries we ship ourselves (/opt/ckiiya).
set -eu
for f in "$@"; do ldd "$f"; done | awk '/=> \// {print $3}' | grep -v '^/opt/ckiiya' | sort -u |
	while read -r lib; do dpkg -S "$(readlink -f "$lib")" 2>/dev/null || dpkg -S "$lib" 2>/dev/null; done |
	cut -d: -f1 | sort -u | grep -v '^libc6$' | paste -sd, | sed 's/,/, /g; s/^/libc6, /; s/, $//'
