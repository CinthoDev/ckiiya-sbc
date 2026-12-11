#!/bin/sh
# Builds the rtpengine daemon (userspace forwarding, with transcoding)
# against the voice-only FFmpeg and packages it as ckiiya-rtpengine.
set -eu
. ./versions.env
OUT=${OUT:-/out}
FF=/opt/ckiiya/ffmpeg

./fetch.sh "https://github.com/sipwise/rtpengine/archive/refs/tags/$RTPENGINE_VERSION.tar.gz" /tmp/rtpengine.tar.gz "$RTPENGINE_SHA256"
mkdir -p /tmp/rtpengine && tar -C /tmp/rtpengine --strip-components=1 -xzf /tmp/rtpengine.tar.gz
cd /tmp/rtpengine

export PKG_CONFIG_PATH=$FF/lib/pkgconfig
export LDFLAGS="-Wl,-rpath,$FF/lib"
export RTPENGINE_VERSION="${RTPENGINE_VERSION#mr}+ckiiya"
# Only the daemon: the recording daemon, kernel module and docs are not used.
make -C daemon -j"$(nproc)" rtpengine
./daemon/rtpengine --version

mkdir -p /stage/ckiiya-rtpengine/usr/bin /stage/ckiiya-rtpengine/usr/share/doc/ckiiya-rtpengine
install -m 0755 -s daemon/rtpengine /stage/ckiiya-rtpengine/usr/bin/rtpengine
cp README.md /stage/ckiiya-rtpengine/usr/share/doc/ckiiya-rtpengine/ 2>/dev/null || true

cd /src/packaging
ffver=$(dpkg-deb -f "$OUT"/ckiiya-ffmpeg_*.deb Version)
deps="ckiiya-ffmpeg (= $ffver), $(./shlibdeps.sh /stage/ckiiya-rtpengine/usr/bin/rtpengine)"
ver="${RTPENGINE_VERSION#mr}"
./mkdeb.sh /stage/ckiiya-rtpengine ckiiya-rtpengine "$ver-1ckiiya" "$OUT" "$deps" \
	"media relay for Ckiiya SBC (rtpengine $RTPENGINE_VERSION)
 The Sipwise rtpengine daemon, built against Ckiiya's voice-only FFmpeg.
 Conflicts with Debian's rtpengine-daemon, which Ckiiya SBC does not use."
du -sh /stage/ckiiya-rtpengine
