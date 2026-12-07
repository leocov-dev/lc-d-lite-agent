# D-Lite

A lightweight alternative to DAKboard's DAK OS for any Raspberry Pi with at least 512 MB of memory. Flash it to an SD card, set up Wi-Fi from your phone, link it to your [DAKboard](https://dakboard.com) account, and the display shows your DAKboard screen.

> **Note:** D-Lite is an independent project. It is not affiliated with or endorsed by DAKboard.

- Built for 512 MB of RAM: a lightweight browser ([Cog](https://github.com/Igalia/cog)/WPE WebKit) instead of Chromium, no desktop.
- Read-only system that survives power cuts.
- Automatic weekly system updates: pick the day and time on the settings page, or turn them off.
- Wi-Fi setup through a captive portal on your phone.
- Shows up in DAKboard's Displays & Devices like a DAK OS device.
- Settings page on your network: orientation, resolution, timezone, screen on/off schedule.

## How to run

1. Download the latest `.img.xz` from [Releases](https://github.com/leocov-dev/lc-d-lite-agent/releases/latest).
2. Flash it to an SD card with [Raspberry Pi Imager](https://www.raspberrypi.com/software/) ("Use custom") or [balenaEtcher](https://etcher.balena.io). No need to decompress it first: both read `.img.xz` directly.
3. Put the card in the Pi, connect the display, and power it on. The display shows the next steps.

<p>
  <img src="docs/images/setup-portal.png" width="300" alt="Wi-Fi setup portal">
  <img src="docs/images/settings.png" width="300" alt="Device settings page">
</p>

**Status:** early development. Works on a test device; a freshly built image has not been tested end to end yet.

Future features:

- [ ] Touch screen support
- [ ] Audio
- [ ] A/B system updates (roll back a bad update)

## Local development

You need [mise](https://mise.jdx.dev) (installs the pinned Go version) and Docker for image builds.

```sh
make -C edge/agent test      # agent unit tests
make -C edge/portal test     # setup portal unit tests
edge/image/build.sh dev      # build the dev image into dist/image/dev/
```

Every merge to `main` gets a new version and a draft GitHub release with the production image. Write commit messages as [Conventional Commits](https://www.conventionalcommits.org): `fix:` bumps the patch, `feat:` the minor, `feat!:` (or a `BREAKING CHANGE:` footer) the major. Publish the draft when it is ready.

Both web pages run on a Mac without a Pi. See [edge/portal](edge/portal/) and [edge/agent](edge/agent/). To copy builds to a test Pi, put `PI_USER` and `PI_HOST` in `.env` and run `make deploy` in either folder.

More: [edge](edge/) (everything that runs on the device), [plan](.plan/d-lite.md).

[AGENTS.md](AGENTS.md)
