#!/bin/sh
# fetch.sh URL OUT [SHA256]: download and check a source tarball.
set -eu
url=$1 out=$2 sum=${3:-}
curl -fsSL --retry 3 -o "$out" "$url"
got=$(sha256sum "$out" | cut -d' ' -f1)
if [ -z "$sum" ]; then
	echo "WARNING: no checksum pinned for $url; saw $got" >&2
elif [ "$got" != "$sum" ]; then
	echo "checksum mismatch for $url: expected $sum, got $got" >&2
	exit 1
fi
