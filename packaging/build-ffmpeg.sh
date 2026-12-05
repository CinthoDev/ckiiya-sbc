#!/bin/sh
# Builds a voice-only FFmpeg (shared libraries only, no programs) into
# /opt/ckiiya/ffmpeg and packages it as ckiiya-ffmpeg. Only the audio
# codecs, filters and formats rtpengine uses are enabled; everything video
# and every network/device feature is left out.
set -eu
. ./versions.env
OUT=${OUT:-/out}
PREFIX=/opt/ckiiya/ffmpeg
SRC=/tmp/ffmpeg-$FFMPEG_VERSION

./fetch.sh "https://ffmpeg.org/releases/ffmpeg-$FFMPEG_VERSION.tar.xz" /tmp/ffmpeg.tar.xz "$FFMPEG_SHA256"
tar -C /tmp -xf /tmp/ffmpeg.tar.xz

amr_codecs="" amr_flags=""
if [ "$WITH_AMR" = yes ]; then
	amr_codecs="libopencore_amrnb,amrnb,amrwb,libopencore_amrwb"
	amr_flags="--enable-version3 --enable-libopencore-amrnb --enable-libopencore-amrwb"
fi

decoders="pcm_alaw,pcm_mulaw,pcm_s16le,pcm_s16be,adpcm_g722,g723_1,g729,adpcm_g726,adpcm_g726le,gsm,gsm_ms,libgsm,libgsm_ms,opus,libopus,libspeex,ilbc,mp3,mp3float,vorbis${amr_codecs:+,$amr_codecs}"
encoders="pcm_alaw,pcm_mulaw,pcm_s16le,pcm_s16be,adpcm_g722,g723_1,adpcm_g726,adpcm_g726le,libgsm,libgsm_ms,libopus,libspeex${amr_codecs:+,libopencore_amrnb}"

cd "$SRC"
# shellcheck disable=SC2086
./configure --prefix=$PREFIX --libdir=$PREFIX/lib --shlibdir=$PREFIX/lib \
	--extra-ldflags="-Wl,-rpath,$PREFIX/lib" \
	--enable-shared --disable-static --enable-pic --disable-programs --disable-doc \
	--disable-autodetect --disable-everything --disable-network \
	--disable-avdevice --disable-swscale --disable-postproc \
	--enable-libopus --enable-libspeex --enable-libgsm $amr_flags \
	--enable-decoder="$decoders" --enable-encoder="$encoders" \
	--enable-parser=opus,g723_1,g729,gsm,mpegaudio,vorbis \
	--enable-demuxer=wav,mp3,ogg,pcm_alaw,pcm_mulaw,g722,g723_1,g729,gsm \
	--enable-muxer=wav,mp3,ogg,pcm_alaw,pcm_mulaw \
	--enable-protocol=file,pipe \
	--enable-filter=abuffer,abuffersink,aformat,aresample,amix,anull,volume,atrim,asetnsamples
make -j"$(nproc)"
make install DESTDIR=/stage/ckiiya-ffmpeg
rm -rf /stage/ckiiya-ffmpeg$PREFIX/share
strip --strip-unneeded /stage/ckiiya-ffmpeg$PREFIX/lib/*.so.*
# Development files stay in the build container (rtpengine links against
# them) but do not go into the package.
mkdir -p $PREFIX && cp -a /stage/ckiiya-ffmpeg$PREFIX/. $PREFIX/
rm -rf /stage/ckiiya-ffmpeg$PREFIX/include /stage/ckiiya-ffmpeg$PREFIX/lib/pkgconfig

cd /src/packaging
deps=$(./shlibdeps.sh /stage/ckiiya-ffmpeg$PREFIX/lib/*.so.*)
./mkdeb.sh /stage/ckiiya-ffmpeg ckiiya-ffmpeg "$FFMPEG_VERSION-1ckiiya" "$OUT" "$deps" \
	"voice codecs for Ckiiya SBC (minimal FFmpeg build)
 FFmpeg $FFMPEG_VERSION built with only the audio codecs, filters and formats
 that rtpengine uses for transcoding: G.711, G.722, G.723.1, G.726, G.729
 (decode), GSM, iLBC (decode), Opus, Speex${amr_codecs:+ and AMR}."
du -sh /stage/ckiiya-ffmpeg
