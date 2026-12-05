# d-lite-agent

Runs the display: shows your DAKboard screen, links the device to your DAKboard account, and serves the settings page.

**Linking:** after Wi-Fi setup the display shows a link code. Sign in at dakboard.com, open **Displays & Devices**, click **Add**, and enter the code. The display then switches to your DAKboard screen. If you remove the device from your account, a new code appears.

**Settings:** open `http://<device IP>/` from your home network (or **View Device Settings** in DAKboard). The first visit asks you to set an admin password. You can change orientation, resolution, timezone, the screen on/off schedule, weekly system updates, the admin password, SSH on/off and keys, relink, and reboot.

The browser restarts every night at midnight, and when you change display settings.

## Build and test

```sh
make test        # unit tests
make build       # out/d-lite-agent for this machine
make build-arm   # out/d-lite-agent-arm for the Pi
make deploy      # copy to the dev Pi from ../../.env
```

## Try it on a Mac

```sh
make build && ./out/d-lite-agent -data-dir /tmp/d-lite-data -browser=false -console-issue "" -manage-listen 127.0.0.1:8080
```

Open http://127.0.0.1:8090 for the display page (link code) and http://127.0.0.1:8080 for settings. This talks to the real dakboard.com.

[AGENTS.md](AGENTS.md)
