# Device image

Builds the Raspberry Pi OS Lite (32-bit, trixie) image for the kiosk: read-only root, a small writable `/data` partition, the setup portal, HDMI at 1920×1080 (the browser is not in the image yet).

```sh
./build.sh dev    # writable root, verbose logs, your SSH key baked in
./build.sh prod   # read-only root, logs in RAM
```

Needs Docker (colima on a Mac is fine). Images land in `dist/image/dev/` or `dist/image/prod/` at the repo root. Flash with Raspberry Pi Imager ("Use custom", no OS customisation) or `dd`.

Log in as `admin`:

- Keyboard, HDMI or serial console: password `kiosk` (prod default). The on-device management portal will be able to change it.
- SSH: key only. Paste your public key into the optional field on the setup page, then `ssh admin@<kiosk-ip>`.

For maintenance, `sudo kiosk-overlay off` and reboot makes the root writable; `sudo kiosk-overlay on` and reboot makes it read-only again.

[AGENTS.md](AGENTS.md)
