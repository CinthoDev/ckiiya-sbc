# Installing Ckiiya SBC

## Option A: Docker Compose (any Linux host)

```sh
git clone https://github.com/CinthoDev/ckiiya-sbc && cd ckiiya-sbc
cp .env.example .env              # optional: change the UI port, pre-create the admin
docker compose up -d --build
```

Data (settings, call records, traces) lives in the `ckiiya-sbc_sbc-data` volume.
Back it up with the UI (Settings → Backup) or by copying the volume.

Upgrading: `git pull && docker compose up -d --build`.

## Option B: Appliance image (VM or bare metal)

Build it (or download it from the CI "image" job):

```sh
sudo apt install mkosi qemu-utils zstd systemd-boot-efi   # mkosi >= 24
sudo ./image/build.sh
```

You get `image/build/ckiiya-sbc-1.0.0-amd64.qcow2` (and `.raw.zst`).

- **Proxmox / KVM**: create a VM with UEFI (OVMF) firmware, 1 to 2 vCPU,
  1 to 2 GB RAM, and import the qcow2 as its disk
  (`qm importdisk <vmid> ckiiya-sbc-1.0.0-amd64.qcow2 <storage>`).
- **Bare metal**: `zstd -dc ckiiya-sbc_1.0.0.raw.zst | sudo dd of=/dev/sdX bs=4M status=progress`.
- **Cloud**: upload the raw image as a custom image (UEFI boot).

The root partition grows to the disk size on first boot. The network uses
DHCP; for a static address edit `/etc/network/interfaces.d/default`:

```
auto eth0
iface eth0 inet static
    address 41.210.0.10/29
    gateway 41.210.0.9
    dns-nameservers 1.1.1.1 8.8.8.8
```

The root account has no password and SSH accepts keys only. Add your key by
mounting the image before first boot, or from the VM console:
`mkdir -p /root/.ssh && nano /root/.ssh/authorized_keys`.

Then open `http://<address>:8080` and create the admin account. The setup
screen asks for a one-time setup token, printed in the service log
(`journalctl -u ckiiya-sbc | grep "setup token"`) and saved in
`/var/lib/ckiiya-sbc/setup-token` until the admin exists.

Services: `ckiiya-sbc`, `ckiiya-sbc-opensips`, `ckiiya-sbc-rtpengine`
(`journalctl -u ckiiya-sbc -f`). The firewall is `/etc/nftables.conf`; adjust the
RTP range there if you change it in Settings.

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
