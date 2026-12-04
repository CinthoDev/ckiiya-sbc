#!/usr/bin/env bash
# End-to-end test against a running Ckiiya SBC stack (docker compose up).
#
# Starts SIPp containers that play a carrier and an Asterisk PBX on a Docker
# bridge network, configures the SBC through its API, places calls both ways
# and checks call records, topology hiding and the untrusted-source defences.
#
#   SBC_IP=<host ip> ADMIN_USER=admin ADMIN_PASSWORD=... tests/e2e.sh
set -euo pipefail

SBC_IP="${SBC_IP:?set SBC_IP to the SBC host address SIPp should call}"
API="${API:-http://127.0.0.1:8080}"
ADMIN_USER="${ADMIN_USER:-admin}"
ADMIN_PASSWORD="${ADMIN_PASSWORD:?set ADMIN_PASSWORD}"
SIPP="${SIPP_IMAGE:-ctaloi/sipp}"
NET=sbc-e2e
CARRIER=172.31.99.20
PBX=172.31.99.10
STRANGER=172.31.99.30
JAR=$(mktemp)
pass=0; fail=0

ok()   { echo "  PASS  $*"; pass=$((pass+1)); }
bad()  { echo "  FAIL  $*"; fail=$((fail+1)); }
api()  { curl -fsS -b "$JAR" -c "$JAR" -H 'Content-Type: application/json' "$@"; }
# Runs SIPp and prints its exit code: 0 = every call succeeded, 1 = some failed.
sipp() { local ip=$1; shift; docker run --rm --network $NET --ip "$ip" --entrypoint sh "$SIPP" -c "mkdir -p pcap && cp *.pcap pcap/ 2>/dev/null; sipp $* -nostdin >/dev/null 2>&1; echo \$?"; }
cleanup() { docker rm -f e2e-carrier e2e-pbx >/dev/null 2>&1 || true; docker network rm $NET >/dev/null 2>&1 || true; rm -f "$JAR"; }
trap cleanup EXIT

echo "== setup"
docker network create --subnet 172.31.99.0/24 $NET >/dev/null
api -X POST "$API/api/login" -d "{\"username\":\"$ADMIN_USER\",\"password\":\"$ADMIN_PASSWORD\"}" >/dev/null
# Remove leftovers from an interrupted run.
for r in $(api "$API/api/routes" | python3 -c 'import json,sys;print(" ".join(str(r["id"]) for r in json.load(sys.stdin) if r["name"].startswith("E2E")))'); do api -X DELETE "$API/api/routes/$r" >/dev/null; done
for e in $(api "$API/api/endpoints" | python3 -c 'import json,sys;print(" ".join(str(e["id"]) for e in json.load(sys.stdin) if e["name"].startswith("E2E")))'); do api -X DELETE "$API/api/endpoints/$e" >/dev/null; done
CID=$(api -X POST "$API/api/endpoints" -d "{\"name\":\"E2E carrier\",\"kind\":\"carrier\",\"host\":\"$CARRIER\",\"port\":5070,\"probe\":false,\"enabled\":true}" | python3 -c 'import json,sys;print(json.load(sys.stdin)["endpoint"]["id"])')
PID=$(api -X POST "$API/api/endpoints" -d "{\"name\":\"E2E PBX\",\"kind\":\"pbx\",\"host\":\"$PBX\",\"port\":5090,\"max_calls\":20,\"enabled\":true}" | python3 -c 'import json,sys;print(json.load(sys.stdin)["endpoint"]["id"])')
R1=$(api -X POST "$API/api/routes" -d "{\"name\":\"E2E out\",\"sources\":[$PID],\"destinations\":[{\"endpoint\":$CID}],\"enabled\":true}" | python3 -c 'import json,sys;print(json.load(sys.stdin)["route"]["id"])')
R2=$(api -X POST "$API/api/routes" -d "{\"name\":\"E2E in\",\"prefix\":\"256\",\"sources\":[$CID],\"destinations\":[{\"endpoint\":$PID}],\"enabled\":true}" | python3 -c 'import json,sys;print(json.load(sys.stdin)["route"]["id"])')
docker run -d --name e2e-carrier --network $NET --ip $CARRIER --entrypoint sipp "$SIPP" -sn uas -i $CARRIER -p 5070 -nostdin -rtp_echo -trace_msg -message_file /tmp/msgs.log >/dev/null
sleep 2

echo "== outbound: PBX -> carrier, with audio"
r=$(sipp $PBX -sn uac_pcap "$SBC_IP:5080" -i $PBX -p 5090 -s 15551234567 -m 3 -r 3 -timeout 60)
[ "$r" = 0 ] && ok "3 calls answered" || bad "outbound calls failed (sipp exit $r)"

echo "== topology hiding"
leaks=$(docker exec e2e-carrier grep -c "$PBX" /tmp/msgs.log || true)
[ "$leaks" = "0" ] && ok "carrier never saw the PBX address" || bad "PBX address appeared $leaks times at the carrier"

echo "== inbound: carrier -> PBX for 256..."
docker rm -f e2e-pbx >/dev/null
docker run -d --name e2e-pbx --network $NET --ip $PBX --entrypoint sipp "$SIPP" -sn uas -i $PBX -p 5090 -nostdin >/dev/null
sleep 1
docker rm -f e2e-carrier >/dev/null
r=$(sipp $CARRIER -sn uac "$SBC_IP:5060" -i $CARRIER -p 5070 -s 256700123456 -m 2 -r 2 -timeout 30)
[ "$r" = 0 ] && ok "2 calls answered" || bad "inbound calls failed (sipp exit $r)"

echo "== no route: carrier -> unknown number"
r=$(sipp $CARRIER -sn uac "$SBC_IP:5060" -i $CARRIER -p 5070 -s 4400000 -m 1 -timeout 10)
[ "$r" = 1 ] && ok "rejected" || bad "no-route call was not rejected (sipp exit $r)"

echo "== stranger gets no answer"
r=$(sipp $STRANGER -sn uac "$SBC_IP:5060" -i $STRANGER -p 5060 -s 15551234567 -m 1 -timeout 6 -recv_timeout 4000)
[ "$r" = 1 ] && ok "ignored" || bad "stranger call was not ignored (sipp exit $r)"

echo "== digest authentication towards the carrier"
api -X PUT "$API/api/endpoints/$CID" -d "{\"name\":\"E2E carrier\",\"kind\":\"carrier\",\"host\":\"$CARRIER\",\"port\":5070,\"auth_user\":\"acct1\",\"auth_pass\":\"secret123\",\"enabled\":true}" >/dev/null
docker rm -f e2e-pbx >/dev/null
docker run -d --name e2e-carrier --network $NET --ip $CARRIER -v "$(cd "$(dirname "$0")" && pwd)/sipp:/scen:ro" --entrypoint sh "$SIPP" \
  -c 'sipp -sf /scen/uas_auth.xml -i '$CARRIER' -p 5070 -nostdin -trace_msg -message_file /tmp/msgs.log; sleep 3600' >/dev/null
sleep 1
r=$(sipp $PBX -sn uac "$SBC_IP:5080" -i $PBX -p 5090 -s 15551234567 -m 1 -timeout 30)
[ "$r" = 0 ] && ok "call answered after 407 challenge" || bad "authenticated call failed (sipp exit $r)"
docker exec e2e-carrier cat /tmp/msgs.log | python3 -c '
import hashlib, re, sys
m = lambda s: hashlib.md5(s.encode()).hexdigest()
h = re.search(r"Proxy-Authorization: Digest (.*)", sys.stdin.read())
if not h: sys.exit(1)
f = dict(re.findall(r"(\w+)=\"?([^\",]+)\"?", h.group(1)))
want = m(m("acct1:" + f["realm"] + ":secret123") + ":" + f["nonce"] + ":" + m("INVITE:" + f["uri"]))
sys.exit(0 if f["response"] == want and f["username"] == "acct1" else 1)' \
  && ok "digest response is correct" || bad "wrong or missing digest response"

sleep 2
echo "== call records"
n=$(api "$API/api/cdrs?q=E2E&limit=500" >/dev/null; api "$API/api/cdrs?limit=500" | python3 -c "
import json,sys; rows=json.load(sys.stdin)['rows']
print(sum(1 for r in rows if r['status']=='answered' and r['src_ep'] in ($PID,$CID) and r['dst_ep'] in ($PID,$CID)))")
[ "$n" -ge 5 ] && ok "$n answered calls recorded" || bad "only $n answered call records"
api "$API/api/security" | python3 -c "import json,sys; d=json.load(sys.stdin); sys.exit(0 if any(e['ip']=='$STRANGER' for e in d['events']) else 1)" \
  && ok "stranger logged as a security event" || bad "no security event for the stranger"
api "$API/api/traces?q=15551234567" | python3 -c "import json,sys; sys.exit(0 if len(json.load(sys.stdin))>0 else 1)" \
  && ok "SIP traces captured" || bad "no SIP traces"

echo "== cleanup"
for r in $R1 $R2; do api -X DELETE "$API/api/routes/$r" >/dev/null; done
for e in $CID $PID; do api -X DELETE "$API/api/endpoints/$e" >/dev/null; done

echo; echo "$pass passed, $fail failed"
[ $fail -eq 0 ]
