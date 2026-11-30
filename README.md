<div align="center">

<img src="static/icon.png" width="80" alt="" />

# TCL TV Remote

**Control your TCL Google TV from your phone’s browser.**
Pair once using the code on your TV. Browse with the direction pad, change the volume or jump straight into Jellyfin.

[Docker Hub](https://hub.docker.com/r/voidversexyz/tcl-tv-remote) · [Quick start](#quick-start) · [Troubleshooting](#troubleshooting) · [GPL-3.0](LICENSE)

<img src="assets/remote.png" width="310" alt="Mobile remote with a direction pad, volume and playback controls, and five app shortcuts" />

</div>

## What you can control

- **Navigation** — direction pad, OK, Home, Back, settings, input and guide.
- **Playback** — play/pause, rewind, fast-forward, channel, volume, mute and power.
- **App shortcuts** — Netflix, YouTube, Prime Video, Apple TV and Jellyfin. Install the corresponding apps on the TV first.

Each instance controls one TV. It uses the Android TV Remote Service built into compatible Google TVs. You can leave Developer Options and USB debugging off. Button behavior depends on the TV and the active app. Voice input is outside the current feature set.

## Quick start

Run the published Go image on a Linux AMD64 Docker host that can reach your TV. In a terminal on that host, replace both example addresses with your own, then choose **Docker Compose** or **Docker Run**.

```sh
export WEB_HOST=192.0.2.10  # LAN IPv4 address of the Docker host
export TV_IP=192.0.2.20     # LAN IPv4 address of the TV
```

### Docker Compose

Save this as `compose.yaml` in your deployment directory. For future Compose commands, you can also save the two address assignments in a `.env` file alongside it.

```yaml
services:
  tv-remote:
    image: voidversexyz/tcl-tv-remote:ba0d822
    init: true
    restart: unless-stopped
    environment:
      WEB_HOST: ${WEB_HOST:?Set WEB_HOST}
      TV_IP: ${TV_IP:?Set TV_IP}
    ports:
      - "${WEB_HOST}:8787:8787"
    volumes:
      - pairing:/data

volumes:
  pairing:
```

Start it from the directory containing `compose.yaml`:

```sh
docker compose up -d
```

### Docker Run

Run this in the terminal where you set the two addresses:

```sh
docker run -d --name tv-remote --init --restart unless-stopped \
  -e WEB_HOST -e TV_IP \
  -p "${WEB_HOST}:8787:8787" \
  -v tv-remote-pairing:/data \
  voidversexyz/tcl-tv-remote:ba0d822
```

### Pair the TV

With the TV awake, open `http://<WEB_HOST>:8787` on your phone over Wi-Fi, using the Docker host’s address. Tap **Pair TV** and enter the six-character code shown on the TV. On iPhone, use **Share → Add to Home Screen** in Safari to keep the remote beside your apps.

Pairing survives container restarts in the volume mounted at `/data`. When upgrading, reuse that volume. For an existing Compose installation, keep the same project name so Compose finds the original volume.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| The page won’t open | The phone must reach `WEB_HOST` on TCP **8787**. Check the address and that Compose shows the service running. |
| The page opens but no pairing code appears | Keep the TV awake and check `TV_IP`. The Docker host must reach the TV on TCP **6467** for pairing and **6466** for controls. If the devices use different VLANs, check the rules between them. |
| The TV goes offline in standby | Some TVs disconnect from the network while asleep. If your model offers **Quick Start** under **Settings → System → Power & Energy**, enable it and test waking the TV again. Otherwise use the physical remote to wake it. |
| The remote stops working after an address change | Update the affected address in `.env` and rerun the Compose start command. DHCP reservations help keep both addresses stable. |

**Keep the remote on a trusted LAN.** Anyone who can reach the page can send commands after pairing. Keep port 8787 off the public internet.

## Implementation and license

The source build uses Go’s standard library for HTTP, TLS and pairing identities. The Android TV pairing and control protocols are implemented in this repository. The final image contains a static executable with the web UI embedded. TCL TV Remote is licensed under the [GNU General Public License v3.0](LICENSE).

App logos are sourced from [Simple Icons v11.15.0](https://github.com/simple-icons/simple-icons/tree/11.15.0/icons).
