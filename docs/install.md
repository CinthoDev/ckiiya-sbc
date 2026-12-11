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

### First start and logging in

The image has no default password: `root` is locked and SSH accepts keys
only. Each appliance makes its own SSH host keys on first start. You get in
one of two ways.

**On the console** (screen or serial). Press Enter at the "first start"
screen and:

1. choose the `root` password (10 characters or more). It is for console
   logins; SSH never accepts it.
2. optionally add an SSH key for `root`: paste it, or type `gh:USERNAME` to
   fetch your GitHub keys, or an `https://` URL of a keys file (handy on a
   screen where you cannot paste).
3. note the web UI address and its one-time setup token, and the SSH host
   key fingerprints to check on your first SSH connection.

If several consoles are attached, the first one where Enter is pressed runs
the setup.

**From the VM host**, without touching the console, the way cloud images
work (no cloud-init needed):

- **Proxmox**: add a "CloudInit Drive" and set "SSH public key" (and
  optionally a password, which Proxmox stores hashed). Other NoCloud
  drives (volume label `cidata`) work the same: `ssh_authorized_keys` in
  user-data. Keys go to `root`, whatever user name is set.
- **OpenStack** config drive (`config-2`): the instance key pair.
- **QEMU / libvirt** systemd credentials, for example
  `-smbios type=11,value=io.systemd.credential:ssh.authorized_keys.root=ssh-ed25519 AAAA...`.
  `passwd.hashed-password.root` sets the root password from a crypt(3) hash
  (`mkpasswd -m yescrypt`).

Plain-text passwords from the host are ignored. When the host provides keys
or a password hash, the console setup is skipped. The same host data is
applied once, so a key you delete later does not come back on reboot.

Then open `http://<address>:8080` and create the first web user with the
setup token. After logging in it is in `/var/lib/ckiiya-sbc/setup-token`
and the service log (`journalctl -u ckiiya-sbc | grep "setup token"`)
until the first web user exists.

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

The images land in `image/build/`. CI does the same on every push to main
and on every pull request that changes more than docs, then boot-tests the
VM image in QEMU. To build them for another branch, run the CI workflow by
hand with "build and boot-test the appliance images".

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
