<div align="center">

<img src="static/icon.png" width="80" alt="" />

# TCL TV Remote

**Control your TCL Google TV from your phone’s browser.**
Pair once using the code on your TV. Browse with the direction pad, change the volume or jump straight into Jellyfin.

[Docker Hub](https://hub.docker.com/r/voidversexyz/tcl-tv-remote) · [Quick start](#quick-start) · [Troubleshooting](#troubleshooting) · [GPL-3.0](LICENSE)

<img src="assets/remote.png" width="310" alt="Mobile remote with a direction pad, volume and playback controls, and four app shortcuts" />

</div>

## What you can control

- **Navigation** — direction pad, OK, Home, Back, settings, input and guide.
- **Playback** — play/pause, rewind, fast-forward, channel, volume, mute and power.
- **App shortcuts** — Netflix, YouTube, Prime Video and Jellyfin. Install the corresponding apps on the TV first.

Each instance controls one TV. It uses the Android TV Remote Service built into compatible Google TVs. You can leave Developer Options and USB debugging off. Button behavior depends on the TV and the active app. Voice input is outside the current feature set.

## Quick start

You’ll need a TCL Google TV, its LAN IPv4 address, and a Docker host with Compose that can reach the TV.

1. Open a terminal in a checkout of this project and create your local configuration:

   ```sh
   cp .env.example .env
   ```

2. Edit `.env` and fill in both values. You can find each device’s address in your router’s device list.

   | Variable | Value |
   | --- | --- |
   | `WEB_HOST` | LAN IPv4 address assigned to the Docker host |
   | `TV_IP` | LAN IPv4 address of the TV |

3. Build and start the Go remote:

   ```sh
   docker compose up -d --build
   ```

4. With the TV awake, open `http://<WEB_HOST>:8787` on your phone, substituting your Docker host’s address. Tap **Pair TV**, then enter the six-character code displayed on the TV. The status changes to **Connected** when the remote is ready.

On iPhone, open the page in Safari and use **Share → Add to Home Screen** to keep the remote beside your apps. The Docker volume at `/data` keeps the pairing identity across container restarts. Deleting that volume requires pairing again.

### Existing installations

Keep the same Compose project name and pairing volume when upgrading. The Go service can read the existing client certificate, private key and paired TV address in `/data`.

[compose.image.yaml](compose.image.yaml) still points to the previous Python release, `04d53ad`, for Linux on AMD64. Use the source build above for the Go version.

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
