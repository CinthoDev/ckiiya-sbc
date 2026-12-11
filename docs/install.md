# Installing Ckiiya SBC

## Option A: Docker Compose (any Linux host)

```sh
git clone https://github.com/CinthoDev/ckiiya-sbc && cd ckiiya-sbc
cp .env.example .env              # optional: change the UI port, pre-create the admin
docker compose up -d --build
```

Data (settings, call records, traces) lives in the `ckiiya-sbc_sbc-data` volume.
Back it up with the UI (Settings → Backup) or by copying the volume.

Upgrading: `git pull && docker compose up -d --build`. The first build compiles
the voice-only FFmpeg and rtpengine, which takes 10 to 15 minutes.

## Option B: Appliance image (VM or physical server)

Download the images from the [releases page](https://github.com/CinthoDev/ckiiya-sbc/releases),
or build them yourself (see "Building the images" below). There are two:

| File | For | Download | Installed |
|---|---|---|---|
| `ckiiya-sbc-<ver>-amd64-vm.qcow2` | KVM, Proxmox, VMware, cloud | about 200 MB | about 380 MB |
| `ckiiya-sbc-<ver>-amd64-metal.img.zst` | physical servers | about 250 MB | about 560 MB |

The VM image uses Debian's small cloud kernel. The metal image uses the
standard kernel plus firmware for common server network cards (Intel,
Broadcom, Realtek) and CPU microcode. Both leave out drivers a server never
needs (graphics, sound, Wi-Fi, Bluetooth, cameras).

### Virtual machine

- **Proxmox / KVM**: create a VM with UEFI (OVMF) firmware, 1 to 2 vCPU,
  1 to 2 GB RAM, and import the qcow2 as its disk
  (`qm importdisk <vmid> ckiiya-sbc-<ver>-amd64-vm.qcow2 <storage>`), 8 GB or more.
- **VMware / Hyper-V**: convert first, e.g. `qemu-img convert -O vmdk ...` or `-O vhdx`.
- **Cloud**: upload the image as a custom image (UEFI boot).

### Physical server

1. Write the image to a USB stick (4 GB or more):
   `zstd -dc ckiiya-sbc-<ver>-amd64-metal.img.zst | sudo dd of=/dev/sdX bs=4M conv=fsync status=progress`
   (on Windows, use balenaEtcher or Rufus, which read .zst files).
2. Boot the server from the stick in UEFI mode. It runs from the stick, so
   you can try it first.
3. Log in on the console and run `ckiiya-sbc-install`. Pick the internal disk
   and type `ERASE` to confirm. Remove the stick and restart.

### First start

On first start the system partition grows to fill the disk, and the console
asks you to choose a password for the `root` account. SSH accepts keys only:
add yours with `mkdir -p /root/.ssh && nano /root/.ssh/authorized_keys`.

Then open `http://<address>:8080` and create the first web user. The setup
screen asks for a one-time setup token, printed in the service log
(`journalctl -u ckiiya-sbc | grep "setup token"`) and saved in
`/var/lib/ckiiya-sbc/setup-token` until the admin exists.

Every wired network port uses DHCP. For a static address, replace
`/etc/systemd/network/50-dhcp.network` with, for example:

```
[Match]
Name=eno1

[Network]
Address=203.0.113.10/29
Gateway=203.0.113.9
DNS=1.1.1.1
DNS=8.8.8.8
```

and run `systemctl restart systemd-networkd`.

Services: `ckiiya-sbc`, `ckiiya-sbc-opensips`, `ckiiya-sbc-rtpengine`
(`journalctl -u ckiiya-sbc -f`). The firewall is `/etc/nftables.conf`; adjust the
RTP range there if you change it in Settings.

Updates: see [updates.md](updates.md).

### Building the images

You need Docker (for the packages) and mkosi 25 (for the image):

```sh
make debs                       # voice-only FFmpeg, rtpengine, OpenSIPS, ckiiya-sbc
sudo ./image/build.sh vm        # or: metal
```

The images land in `image/build/`. The CI workflow does the same when run
with "build images", and boot-tests the VM image in QEMU.

## Sizing

| Concurrent calls | vCPU | RAM | Notes |
|---|---|---|---|
| up to 100 | 1 | 1 GB | userspace media relay |
| up to 500 | 2 | 2 GB | |
| 500+ | 4+ | 4 GB | consider kernel-mode rtpengine (v2) |

## Securing the web UI

The UI listens on port 8080 over plain HTTP. Restrict it to your management
network in the firewall, or serve it over HTTPS by setting `SBC_WEB_CERT` and
`SBC_WEB_KEY` (in `.env` or `/etc/default/ckiiya-sbc`).
