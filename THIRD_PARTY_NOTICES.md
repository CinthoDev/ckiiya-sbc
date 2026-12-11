# Third-party software

Ckiiya SBC itself is GPL-2.0 (see [LICENSE](LICENSE)). The container images
and the appliance image built from this repository also contain the
third-party software below, under their own licences.

## Programs shipped in the images

| Component | Licence | Where it comes from | Source code |
|---|---|---|---|
| OpenSIPS 3.6 | GPL-2.0-or-later | `opensips/opensips:sbc-ce` container (digest pinned in [opensips/Dockerfile](opensips/Dockerfile)); `opensips*` packages from apt.opensips.org in the appliance image | <https://github.com/OpenSIPS/opensips> (tag matching the shipped version), <https://apt.opensips.org> (Debian source packages) |
| rtpengine (Sipwise) mr13.2 | GPL-3.0 | `fonoster/rtpengine` container (digest pinned in [rtpengine/Dockerfile](rtpengine/Dockerfile)); `rtpengine-daemon` package in the appliance image | <https://github.com/sipwise/rtpengine> (tag `mr13.2.x` matching the shipped version) |
| Debian 12 and Alpine base systems | Various (mostly GPL, LGPL, MIT, BSD) | Base layers of the images | <https://sources.debian.org>, <https://gitlab.alpinelinux.org/alpine/aports> |

Each container image keeps its upstream licence files (for example under
`/usr/share/doc/*/copyright` on Debian-based images).

### Written offer

For at least three years after we last distribute a given image, the
Ckiiya SBC maintainers will give anyone who asks a complete copy of the
corresponding source code for the GPL-licensed programs in it (OpenSIPS,
rtpengine and the GPL parts of the base system), on a medium customarily used
for software interchange, for no more than the cost of making the copy. Ask
by opening an issue at <https://github.com/CinthoDev/ckiiya-sbc/issues> and
naming the image and version. Release builds also publish the matching source
archives next to the image where possible.

## Bundled with the web UI

| Component | Licence | Licence text |
|---|---|---|
| DM Sans (via @fontsource/dm-sans) | SIL Open Font License 1.1 | [licenses/OFL-1.1-dm-sans.txt](licenses/OFL-1.1-dm-sans.txt) |
| DM Mono (via @fontsource/dm-mono) | SIL Open Font License 1.1 | [licenses/OFL-1.1-dm-mono.txt](licenses/OFL-1.1-dm-mono.txt) |
| Sora (via @fontsource/sora) | SIL Open Font License 1.1 | [licenses/OFL-1.1-sora.txt](licenses/OFL-1.1-sora.txt) |
| React, React Router | MIT | <https://github.com/facebook/react>, <https://github.com/remix-run/react-router> |
| Lucide icons (lucide-react) | ISC | <https://github.com/lucide-icons/lucide> |

The font licences are also served by the UI at `/licenses/`.

## Go modules in the control service

See [control/go.mod](control/go.mod). All are under licences compatible with
GPL-2.0 (BSD-style or MIT); their licence texts are in the module sources.
