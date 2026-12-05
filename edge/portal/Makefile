# Portal build. Go version pinned in the repo mise.toml.
VERSION ?= 0.0.0-dev
GO      ?= mise exec -- go
OUT     ?= out
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: test build-arm deploy clean

test:
	$(GO) vet ./...
	$(GO) test -race ./...

# Static ARMv6 hard-float binary: runs on Zero W and Zero 2 W.
build-arm:
	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(OUT)/d-lite-portal ./cmd/portal

# Copy binary and unit to the dev Pi (PI_USER/PI_HOST from repo-root .env).
deploy: build-arm
	. ../../.env && scp $(OUT)/d-lite-portal deploy/d-lite-portal.service $$PI_USER@$$PI_HOST:/tmp/ && \
	ssh $$PI_USER@$$PI_HOST 'sudo -n install -m 0755 /tmp/d-lite-portal /usr/local/bin/d-lite-portal && \
	  sudo -n install -m 0644 /tmp/d-lite-portal.service /etc/systemd/system/d-lite-portal.service && \
	  sudo -n systemctl daemon-reload && /usr/local/bin/d-lite-portal -version'

clean:
	rm -rf $(OUT)
