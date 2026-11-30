# Portal build. Go version pinned in the repo mise.toml.
VERSION ?= 0.1.0-dev
GO      ?= mise exec -- go
OUT     ?= out
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: test build-arm deploy clean

test:
	$(GO) vet ./...
	$(GO) test -race ./...

# Static ARMv6 hard-float binary: runs on Zero W and Zero 2 W.
build-arm:
	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(OUT)/kiosk-portal ./cmd/portal

# Copy binary and unit to the dev Pi (PI_USER/PI_HOST from repo-root .env).
deploy: build-arm
	. ../../.env && scp $(OUT)/kiosk-portal deploy/kiosk-portal.service $$PI_USER@$$PI_HOST:/tmp/ && \
	ssh $$PI_USER@$$PI_HOST 'sudo -n install -m 0755 /tmp/kiosk-portal /usr/local/bin/kiosk-portal && \
	  sudo -n install -m 0644 /tmp/kiosk-portal.service /etc/systemd/system/kiosk-portal.service && \
	  sudo -n systemctl daemon-reload && /usr/local/bin/kiosk-portal -version'

clean:
	rm -rf $(OUT)
