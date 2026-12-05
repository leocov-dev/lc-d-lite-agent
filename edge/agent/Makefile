# d-lite-agent build. Go version pinned in the repo mise.toml. No cgo.
# VERSION is semver (MAJOR.MINOR.PATCH); DAKboard gets MAJOR.MM (cmd/agent/release.go).
VERSION ?= 0.0.0-dev
GO      ?= mise exec -- go
OUT     ?= out
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: test build build-arm deploy clean

test:
	$(GO) vet ./...
	$(GO) test -race ./...

# Host build, for running against dakboard.com on a dev machine.
build:
	$(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(OUT)/d-lite-agent ./cmd/agent

# Static ARMv6 hard-float binary: runs on Zero W and Zero 2 W.
build-arm:
	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(OUT)/d-lite-agent-arm ./cmd/agent

# Copy binary and unit to the dev Pi (PI_USER/PI_HOST from repo-root .env).
deploy: build-arm
	. ../../.env && scp $(OUT)/d-lite-agent-arm deploy/d-lite-agent.service $$PI_USER@$$PI_HOST:/tmp/ && \
	ssh $$PI_USER@$$PI_HOST 'sudo -n install -m 0755 /tmp/d-lite-agent-arm /usr/local/bin/d-lite-agent && \
	  sudo -n install -m 0644 /tmp/d-lite-agent.service /etc/systemd/system/ && \
	  sudo -n systemctl daemon-reload && /usr/local/bin/d-lite-agent -version'

clean:
	rm -rf $(OUT)
