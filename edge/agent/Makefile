# Agent build. Go version pinned in the repo mise.toml. No cgo.
VERSION ?= 0.1.0-dev
GO      ?= mise exec -- go
OUT     ?= out
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: test e2e build-arm deploy clean

test:
	$(GO) vet ./...
	$(GO) vet -tags e2e ./...
	$(GO) test -race ./...

# Against a local management server (started by the script). Needs Node via mise.
e2e:
	./scripts/e2e.sh

# Static ARMv6 hard-float binary: runs on Zero W and Zero 2 W.
build-arm:
	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(OUT)/kiosk-agent ./cmd/agent

# Copy binary and unit to the dev Pi (PI_USER/PI_HOST from repo-root .env).
deploy: build-arm
	. ../../.env && scp $(OUT)/kiosk-agent deploy/kiosk-agent.service deploy/kiosk-agent.path $$PI_USER@$$PI_HOST:/tmp/ && \
	ssh $$PI_USER@$$PI_HOST 'sudo -n install -m 0755 /tmp/kiosk-agent /usr/local/bin/kiosk-agent && \
	  sudo -n install -m 0644 /tmp/kiosk-agent.service /tmp/kiosk-agent.path /etc/systemd/system/ && \
	  sudo -n systemctl daemon-reload && /usr/local/bin/kiosk-agent -version'

clean:
	rm -rf $(OUT)
