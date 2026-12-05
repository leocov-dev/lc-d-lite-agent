# Device image

Builds one Raspberry Pi OS Lite (32-bit, trixie) image for the Pi Zero W, Zero 2 W, Pi 3, Pi 4 and Pi 5: read-only root, a small writable `/data` partition, the setup portal, and `d-lite-agent` with the Cog browser on HDMI at the display's native resolution (capped at 1920 wide).

```sh
./build.sh dev    # writable root, verbose logs, your SSH key baked in
./build.sh prod   # read-only root, logs in RAM
```

Needs Docker (colima on a Mac is fine). Images land in `dist/image/dev/` or `dist/image/prod/` at the repo root. Flash with Raspberry Pi Imager ("Use custom", no OS customisation) or `dd`.

Log in as `admin`:

- Keyboard, HDMI or serial console: the admin password you chose on the setup page (`d-lite` before setup). Change it on the settings page.
- SSH: key only. Paste your public key on the setup page or the settings page, then `ssh admin@<d-lite-ip>`.

System updates install once a week (default Sunday 3:00; set on the settings page): the device restarts twice and the display shows the progress.

For maintenance, `sudo d-lite-overlay off` and reboot makes the root writable; `sudo d-lite-overlay on` and reboot makes it read-only again.

[AGENTS.md](AGENTS.md)
