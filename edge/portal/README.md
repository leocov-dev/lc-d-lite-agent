# Setup portal

First-boot and recovery captive portal for Wi-Fi setup.

On first boot the device opens a Wi-Fi network named `d-lite-setup-XXXX`, and the display shows its name. Join it with a phone and fill in the form: your Wi-Fi, timezone, and optionally an admin password and SSH key. The phone drops off the setup network while the device tests the Wi-Fi; if something fails, the setup network comes back with the error. When it works, the display shows a code to link the display to DAKboard.

The setup network comes back only if the device cannot join its Wi-Fi. Losing internet does not bring it back.

## Build and test

```sh
make test        # unit tests
make build-arm   # out/d-lite-portal for the Pi
make deploy      # copy to the dev Pi from ../../.env
```

## Try it on a Mac

```sh
go run ./cmd/portal -listen :8081 -data-dir /tmp/portal-data -dev-fake-network
```

Open http://localhost:8081. Wi-Fi is faked.

[AGENTS.md](AGENTS.md)
