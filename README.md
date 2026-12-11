# Ckiiya SBC

An open source Session Border Controller built on **OpenSIPS 3.6** and
**rtpengine**, with a small control service and a modern web UI for
configuration, live dashboards and call statistics. It runs as a Docker
Compose stack or as a lightweight Debian appliance image.

```
            Internet / carriers                         LAN
   ┌──────────────┐   SIP :5060   ┌───────────────────┐  SIP :5080  ┌──────────┐
   │ SIP trunks   │◀────────────▶│   OpenSIPS (SBC)   │◀──────────▶│ Asterisk │
   └──────────────┘               │ topology hiding   │             │ / PBX    │
          ▲                       │ ACL, flood, auth  │             └──────────┘
          │ RTP / SRTP            │ routing, failover │                  ▲
          ▼                       └─────────┬─────────┘                  │ RTP
   ┌──────────────────────────────┐         │ MI, events, HEP            │
   │ rtpengine (media relay, SRTP)│◀────────┼────────────────────────────┘
   └──────────────────────────────┘         ▼
                                  ┌───────────────────┐
                                  │ ckiiya-sbc  (Go)        │──▶ web UI :8080
                                  │ API, config gen,  │
                                  │ CDRs, SIP traces, │
                                  │ stats (SQLite)    │
                                  └───────────────────┘
```

## What v1 does

**Core SBC**
- Topology hiding: Via, Record-Route, Contact and Call-ID are rewritten, and
  From/To hosts are replaced, so a carrier never sees your PBX's address.
- Trusted endpoints only: calls from addresses that are not a configured trunk
  or PBX are silently dropped.
- Flood protection (pike) for unknown sources, per-trunk calls-per-second and
  concurrent call limits, SIP scanner detection, a blocklist, and automatic
  bans of repeat offenders.
- Routing by source trunk and dialled-number prefix (longest match), with
  ordered failover or weighted load balancing, and health checks (SIP OPTIONS)
  that take dead trunks out of rotation.
- Number manipulation per trunk (strip digits, add a prefix).
- Digest authentication towards carriers that challenge INVITEs, and outbound
  registration for carriers that need it.
- Media anchored through rtpengine on separate public and private interfaces,
  with RTP to SRTP conversion per trunk. NAT is handled with an advertised public IP.
- UDP, TCP and TLS (self-signed certificate generated until you add your own).

**Web UI and statistics**
- Dashboard: active calls, calls per second, answer rate (ASR), average call
  length (ACD), media bandwidth, rejected traffic, trunk health, CPU/memory/disk.
- Calls in progress and searchable call history with CSV export and MOS
  (when phones send RTCP).
- SIP trace for every call with a ladder diagram (a built-in HEP collector, so
  no Homer needed).
- Security page: blocklist, top offenders, recent attacks.
- Settings, users (admin and read-only roles), backup and restore.
- Light and dark mode.

Changes to trunks, routes and the blocklist are applied **live** (no restart,
no dropped calls). Network settings restart the SIP service, and the UI says so.

## Quick start (Docker Compose)

Requirements: a Linux host with Docker, ideally with its own public IP or a
1:1 NAT. All services use host networking.

```sh
git clone https://github.com/CinthoDev/ckiiya-sbc && cd ckiiya-sbc
docker compose up -d --build
```

Open `http://<host>:8080` and create the admin account. The setup screen asks
for a one-time setup token, which only someone with access to the host can read:

```sh
docker compose logs ckiiya-sbc | grep "setup token"
```

Then:

1. **Settings → Network**: set the *Public IP* if the box is behind NAT.
2. **Trunks & PBXs**: add your carrier trunk and your Asterisk PBX.
3. **Routing**: add a route *from Asterisk, any number → carrier*, and a route
   *from carrier, your DID prefix → Asterisk*. A route with no source picked
   takes calls from your PBXs only; carriers must be picked by name.
4. Point Asterisk's trunk at `<sbc-ip>:5080` (see [docs/asterisk.md](docs/asterisk.md)).

Open these on your firewall: UDP/TCP 5060 (carriers), 5080 (PBX side, LAN
only ideally), TCP 5061 if TLS is on, UDP 20000-30000 (RTP), TCP 8080 (UI,
restrict to your admin network).

## Appliance image

`image/` builds two Debian 12 images: one for virtual machines (about
200 MB to download) and one for physical servers that boots from USB and
installs to a disk. They run OpenSIPS, rtpengine (with a voice-only FFmpeg for
transcoding) and ckiiya-sbc as systemd services, with an nftables firewall,
SSH keys only, nightly Debian security updates, and signed offline updates
with automatic rollback. See [docs/install.md](docs/install.md) and
[docs/updates.md](docs/updates.md).

```sh
make debs && sudo ./image/build.sh vm     # or: metal
```

## Repository layout

| Path | What |
|---|---|
| `control/` | Go control service: API, config generator, collectors, embedded UI |
| `control/internal/opensips/opensips.cfg.tmpl` | The OpenSIPS SBC script |
| `web/` | React + Tailwind UI |
| `packaging/` | Builds of FFmpeg (voice-only), rtpengine and the .deb packages; slim container images |
| `image/` | mkosi appliance images (vm, metal) |
| `tools/`, `.github/workflows/` | CI, releases, and the weekly upstream watch |
| `tests/e2e.sh` | End-to-end SIP tests with SIPp |
| `docs/` | Install, Asterisk and architecture notes |

## Testing

```sh
make test                                              # Go unit tests
docker compose up -d --build
SBC_IP=<host ip> ADMIN_PASSWORD=<pw> tests/e2e.sh      # SIPp: calls both ways, audio,
                                                       # topology hiding, auth, ACL
```

## Not in v1 (planned)

- High availability (two nodes, OpenSIPS clustering, floating IP).
- WebRTC / WebSocket clients and phone registration through the SBC.
- Transcoding (rtpengine can do it, not exposed yet).
- Let's Encrypt for SIP TLS and the UI, and in-place image upgrades (A/B).
- Prometheus metrics endpoint.

## License

Ckiiya SBC is GPL-2.0, matching OpenSIPS. The images also ship rtpengine
(GPL-3.0) and other third-party software as separate programs; see
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) for their licences, source
links and the written source offer.
