#!/bin/sh
# Runs rtpengine with the config rendered by ckiiya-sbc and restarts it when the
# config changes (only happens when network settings change).
set -u
CONF="${SBC_DATA_DIR:-/var/lib/ckiiya-sbc}/rtpengine/rtpengine.conf"
PID=""
stop() {
	[ -n "$PID" ] || return 0
	kill -TERM "$PID" 2>/dev/null; wait "$PID" 2>/dev/null; PID=""
}
trap 'stop; exit 0' TERM INT
echo "waiting for $CONF from ckiiya-sbc..."
while [ ! -s "$CONF" ]; do sleep 1; done
SUM=""
while :; do
	NEW=$(md5sum "$CONF" | cut -d' ' -f1)
	if [ "$NEW" != "$SUM" ]; then
		[ -n "$SUM" ] && echo "config changed, restarting rtpengine"
		stop
		rtpengine --config-file="$CONF" --foreground --log-stderr &
		PID=$!
		SUM="$NEW"
	fi
	if ! kill -0 "$PID" 2>/dev/null; then
		wait "$PID"; echo "rtpengine exited ($?), restarting"; sleep 2
		rtpengine --config-file="$CONF" --foreground --log-stderr &
		PID=$!
	fi
	sleep 2
done
