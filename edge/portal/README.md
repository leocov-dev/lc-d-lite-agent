# Provisioning portal

First-boot and recovery captive portal. Sets up Wi-Fi and (being reworked) registers the display with DAKboard.

> Registration still targets the old backend (`/api/v1/devices/register`, pairing code). It is being replaced by DAKboard registration; see [../../.plan/dak-os-lite.md](../../.plan/dak-os-lite.md).

On first boot the kiosk opens a Wi-Fi network named `Kiosk-Setup-XXXX`. Join it with a phone, fill in the form, and the kiosk joins your Wi-Fi and registers with the server. The phone drops off the setup network while the kiosk tests the Wi-Fi; if something fails, the setup network comes back with the error.

## Build and test

```sh
make test        # unit tests
make build-arm   # out/kiosk-portal for Zero W / Zero 2 W
make deploy      # copy to the dev Pi from ../../.env
```

## Try it on a Mac

```sh
go run ./cmd/portal -listen :8081 -data-dir /tmp/portal-data -dev-fake-network
```

Open http://localhost:8081. Wi-Fi is faked; registration hits a real server.

[AGENTS.md](AGENTS.md)
