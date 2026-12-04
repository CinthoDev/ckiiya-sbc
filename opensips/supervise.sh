#!/bin/sh
# Runs OpenSIPS with the config rendered by ckiiya-sbc, and restarts it when that
# config changes. A config that fails `opensips -C` is never loaded: the
# running instance keeps going and the error is reported to control/the UI.
set -u
DIR="${SBC_DATA_DIR:-/var/lib/ckiiya-sbc}/opensips"
CFG="$DIR/opensips.cfg"
STATUS="$DIR/status.json"
PID=""

json_escape() { sed -e 's/\\/\\\\/g' -e 's/"/\\"/g' | tr '\n' ' ' | cut -c1-2000; }

status() { # state, message
	printf '{"state":"%s","message":"%s","ts":%s}\n' "$1" "$(printf '%s' "$2" | json_escape)" "$(date +%s)" > "$STATUS.tmp"
	mv "$STATUS.tmp" "$STATUS"
}

check() {
	out=$(opensips -C -f "$CFG" 2>&1)
	rc=$?
	# Some versions exit 0 on parse errors, so also look for the OK line.
	printf '%s' "$out" | grep -q "config file ok" || rc=1
	if [ $rc -ne 0 ]; then
		status "invalid" "$(printf '%s' "$out" | grep -E 'ERROR|CRITICAL' | tail -5)"
	fi
	return $rc
}

start() {
	opensips -F -f "$CFG" &
	PID=$!
	status "running" "started"
}

stop() {
	[ -n "$PID" ] || return 0
	kill -TERM "$PID" 2>/dev/null
	i=0
	while kill -0 "$PID" 2>/dev/null && [ $i -lt 50 ]; do sleep 0.2; i=$((i+1)); done
	kill -KILL "$PID" 2>/dev/null
	wait "$PID" 2>/dev/null
	PID=""
}

trap 'stop; exit 0' TERM INT

echo "waiting for $CFG from ckiiya-sbc..."
while [ ! -s "$CFG" ]; do sleep 1; done
mkdir -p /run/opensips

SUM=""
while :; do
	NEW=$(cat "$CFG" "$DIR"/db/version 2>/dev/null | md5sum | cut -d' ' -f1)
	if [ "$NEW" != "$SUM" ]; then
		if check; then
			[ -n "$SUM" ] && echo "config changed, restarting OpenSIPS"
			stop
			start
		elif [ -z "$PID" ]; then
			echo "config is invalid and nothing is running; waiting for a fix"
		fi
		SUM="$NEW"
	fi
	if [ -n "$PID" ] && ! kill -0 "$PID" 2>/dev/null; then
		wait "$PID"
		rc=$?
		PID=""
		echo "OpenSIPS exited with code $rc"
		status "crashed" "OpenSIPS exited with code $rc; restarting"
		sleep 2
		check && start
	fi
	sleep 2
done
