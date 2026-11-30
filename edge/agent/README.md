# Device agent

Go service on the kiosk. Keeps the MQTT connection to the server, sends heartbeats and events, applies config changes, and runs remote commands (restart, refresh, reregister). Image download and display come in Phase 5.

```sh
make test        # unit tests
make e2e         # against a local management server
make build-arm   # out/kiosk-agent for the Pi
```

[AGENTS.md](AGENTS.md)
