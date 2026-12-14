# Updates

Ckiiya SBC appliances get two kinds of updates.

## 1. Debian security fixes, nightly (online)

If the appliance can reach the internet, a timer installs Debian security
fixes every night between 03:00 and 05:00. Only the security archive is
used, and services that still use a replaced library are restarted. If a new
Linux kernel arrives, Settings > Updates asks you to restart at a quiet
time. Turn it off in Settings > Updates.

Offline appliances get the same fixes inside every update file.

## 2. Ckiiya SBC releases, as signed update files (online or offline)

Each release publishes `ckiiya-sbc-<ver>-amd64.update`. It holds the
Ckiiya packages (control service, OpenSIPS, rtpengine, voice-only FFmpeg)
and the Debian security fixes for everything on the appliance at release time.

Install it in any of these ways:

- **Online**: Settings > Updates > Check now > Download and install, or
  turn on "Install new releases automatically" (checked daily).
- **Offline, web UI**: download the file elsewhere, then Settings > Updates >
  Install from file.
- **Offline, USB**: copy the file to a USB stick, then on the console:

      mount /dev/sdb1 /mnt && ckiiya-sbc update apply /mnt/ckiiya-sbc-1.0.1-amd64.update

Every install:

1. checks the file's signature against the keys in
   `/usr/share/ckiiya-sbc/update-keys/` and every package's checksum;
2. installs only what is newer than what is installed (Debian packages
   only if they are installed already);
3. restarts the services whose packages changed;
4. checks that the SIP service, the media relay and the web UI answer;
5. if that check fails within 90 seconds, reinstalls the previous Ckiiya,
   OpenSIPS, rtpengine and FFmpeg packages and restarts them. Debian
   security fixes stay installed.

The result and a log are shown in Settings > Updates and with
`ckiiya-sbc update status`. Calls in progress may drop while services restart,
so install at a quiet time.

`ckiiya-sbc update verify FILE` shows what a file contains without installing it.

## Online update server

By default the appliance looks at
`https://github.com/CinthoDev/ckiiya-sbc/releases/latest/download/latest.json`.
That only works while the repository is public. To use your own mirror,
copy `latest.json` and the `.update` file of each release to a web server
and set its address in Settings > Updates.

## How releases are made

- **CI** (every push and pull request) builds the packages and slim container
  images, runs the SIP end-to-end tests, and tests the updater (install,
  wrong signature refused, rollback after a failed health check). With
  "build images" it also builds both appliance images and boots the VM
  image in QEMU.
- **Watch upstream** (weekly, Monday 04:17 UTC) looks for new FFmpeg,
  rtpengine and OpenSIPS releases in the series in use, and in the first week
  of each month for new Debian security fixes. If anything changed, it bumps
  the patch version, opens a pull request named "Upstream updates for X.Y.Z"
  and runs CI with image builds on it. A new FFmpeg or rtpengine *series*
  is only reported, because it needs a person to test it.
- **Release** runs when `VERSION` changes on `main` (merging that pull
  request does it): it builds everything again, adds the current Debian
  security fixes, signs the update file, and publishes the GitHub release
  with both images, the update file and `latest.json`.

### One-time setup

1. Create the signing key and add it as a secret: see
   [packaging/update-keys/README.md](../packaging/update-keys/README.md).
2. In the repository's Settings > Actions > General, turn on
   "Allow GitHub Actions to create and approve pull requests".
