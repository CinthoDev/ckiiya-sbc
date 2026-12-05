# Connecting Asterisk

Ckiiya SBC treats your Asterisk box as a **PBX** endpoint on the private side.
Asterisk sends all outside calls to the SBC's private port (5080 by default),
and the SBC delivers incoming carrier calls to Asterisk.

## 1. In the Ckiiya SBC UI

**Trunks & PBXs → Add PBX**

| Field | Value |
|---|---|
| Name | Asterisk |
| Host | Asterisk's LAN address, e.g. `10.0.0.20` |
| Port | `5060` (where Asterisk listens) |
| Network side | Private (LAN) |
| Max concurrent calls | your licence or channel limit, or 0 |

**Routing**

- *Outbound*: from **Asterisk**, number starts with *(empty)* → your carrier.
- *Inbound*: from **your carrier**, number starts with your DID range
  (e.g. `25641` for 0414-numbers in international format) → **Asterisk**.

## 2. In Asterisk (PJSIP)

```ini
; /etc/asterisk/pjsip.conf
[transport-udp]
type = transport
protocol = udp
bind = 0.0.0.0:5060

[ckiiya-sbc]
type = endpoint
transport = transport-udp
context = from-sbc            ; incoming calls land here
disallow = all
allow = alaw,ulaw             ; G.711 alaw is the norm in Uganda
aors = ckiiya-sbc
direct_media = no
rtp_symmetric = yes

[ckiiya-sbc]
type = aor
contact = sip:10.0.0.2:5080   ; the SBC's private address and port
qualify_frequency = 30

[ckiiya-sbc]
type = identify
endpoint = ckiiya-sbc
match = 10.0.0.2              ; accept calls from the SBC only
```

Dial out through the SBC:

```ini
; /etc/asterisk/extensions.conf
[from-internal]
exten => _0XXXXXXXXX,1,Dial(PJSIP/256${EXTEN:1}@ckiiya-sbc,60)
exten => _256XXXXXXXXX,1,Dial(PJSIP/${EXTEN}@ckiiya-sbc,60)

[from-sbc]
exten => _X.,1,Goto(ivr,s,1)  ; or route DIDs to extensions
```

No registration is needed between Asterisk and the SBC: the SBC trusts
Asterisk's IP, and Asterisk trusts the SBC's IP.

FreePBX: create a **PJSIP trunk** with *SIP Server* = SBC private IP,
*SIP Server Port* = 5080, *Authentication* = None, *Registration* = None,
*Match (Permit)* = SBC IP.

## 3. Your carrier

Give the carrier the SBC's **public** IP (and port 5060) as your signalling
and media address. If they authenticate by username/password, enter it on the
carrier trunk, and tick *Register with this trunk* if they require
registration.
