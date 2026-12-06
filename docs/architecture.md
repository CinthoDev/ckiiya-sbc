# Architecture

Three processes share one data directory (`/var/lib/ckiiya-sbc`) and talk over
localhost only.

| Process | Role |
|---|---|
| **ckiiya-sbc** | Owns all state in SQLite (`sbc.db`). Serves the API and the UI. Renders `opensips/opensips.cfg`, the db_text tables in `opensips/db/`, and `rtpengine/rtpengine.conf`. Receives CDR and security events, and HEP traces. Samples statistics every 10 s. |
| **OpenSIPS** | The SBC. Run by `supervise.sh`, which syntax-checks every new `opensips.cfg` (`opensips -C`) before restarting, so a bad config never takes the SBC down; the result is written to `opensips/status.json` and shown in the UI. |
| **rtpengine** | Media relay with two logical interfaces, `pub` and `priv`. Userspace forwarding. |

## Data flow

| From → to | Channel | Used for |
|---|---|---|
| ckiiya-sbc → OpenSIPS | db_text files + MI `dbt_reload`, `address_reload`, `dr_reload`, `reg_reload` (UDP 8899) | Live changes to trunks, routes, blocklist |
| ckiiya-sbc → OpenSIPS | `opensips.cfg` (supervisor restarts) | Listeners, ports, timers, security settings |
| OpenSIPS → ckiiya-sbc | event_datagram, JSON (UDP 9070) | `E_ACC_CDR`, `E_ACC_MISSED_EVENT`, `E_SBC_SECURITY` |
| OpenSIPS → ckiiya-sbc | HEPv3 (UDP 9060) | SIP traces |
| ckiiya-sbc → OpenSIPS | MI `get_statistics`, `dlg_list_ctx`, `dr_gw_status`, `reg_list`, `profile_get_values` | Dashboard, active calls, trunk status |
| ckiiya-sbc → rtpengine | Prometheus `/metrics` (HTTP 9101) | Media sessions, packets, bandwidth |
| OpenSIPS → rtpengine | ng protocol (UDP 2223) | Media offer/answer/delete |

## Call handling (opensips.cfg.tmpl)

1. Drop blocklisted sources (address group 9999).
2. Identify the source endpoint from the address table (group 1). Unknown
   sources are checked against the scanner User-Agent list and pike flood
   detection, and are never answered. Known trunks and PBXs are never
   reported as scanners, so forged packets can't get them auto-banned.
3. In-dialog requests are matched by topology hiding and relayed.
4. New INVITEs: per-endpoint CPS (ratelimit) and concurrent-call limits
   (dialog profiles), then `do_routing(<source endpoint id>)` picks
   destinations. Each destination's attributes (endpoint id, media type,
   network side, limits, credentials) ride along as gateway attrs.
5. rtpengine anchors media with `direction=<src net> direction=<dst net>`
   and RTP/AVP or RTP/SAVP per side. If rtpengine is down the call is
   rejected with 503 rather than leaking addresses in SDP.
6. Topology hiding (`topology_hiding("UC")`) plus From/To host rewrite.
7. Failure route: answer 401/407 with the trunk's credentials (realm taken
   from the challenge), or fail over to the next gateway on 408/5xx.

## Routing model

- An **endpoint** is a carrier trunk or a PBX. It becomes one address-table
  entry per allowed IP and one drouting gateway (`ep<id>`).
- A **route** becomes one drouting rule: `groupid` = source endpoint ids,
  `prefix` = number prefix, `gwlist` = destinations in order (or with
  weights, `sort_alg=W`).

## Storage and retention

SQLite in WAL mode. CDRs (default 90 days), SIP traces (24 h), metric
samples (14 days) and security events (30 days) are pruned automatically.
