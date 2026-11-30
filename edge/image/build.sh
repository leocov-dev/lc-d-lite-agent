#!/usr/bin/env bash
# Build the kiosk OS image with pi-gen in Docker.
# Usage: ./build.sh dev|prod
# Output: dist/image/<variant>/ in the repo root (image, .info, logs).
set -euo pipefail

VARIANT="${1:-}"
case "$VARIANT" in dev|prod) ;; *) echo "usage: $0 dev|prod" >&2; exit 2 ;; esac

HERE="$(cd "$(dirname "$0")" && pwd)"
REPO="$(cd "$HERE/../.." && pwd)"
PI_GEN_REPO=https://github.com/RPi-Distro/pi-gen.git
PI_GEN_COMMIT=6e3ff62bfd9c690a6a3d1d7de259d5e0af40cb78 # master, trixie, 2026-11-06
# Outside the repo: the repo is on iCloud (and has a space in its path),
# and pi-gen refuses paths with spaces.
WORK="${KIOSK_IMAGE_WORK:-$HOME/.cache/lc-display-cast-relay/image}"
PI_GEN="$WORK/pi-gen"

# pi-gen at the pinned commit, with our patch and stage.
if [ ! -d "$PI_GEN/.git" ]; then
	git clone --quiet "$PI_GEN_REPO" "$PI_GEN"
fi
git -C "$PI_GEN" fetch --quiet origin "$PI_GEN_COMMIT"
git -C "$PI_GEN" checkout --quiet --force "$PI_GEN_COMMIT"
git -C "$PI_GEN" clean --quiet -fdx -e deploy
git -C "$PI_GEN" apply "$HERE/patches/pi-gen.patch"
rsync -a --delete "$HERE/stage-kiosk/" "$PI_GEN/stage-kiosk/"

# CONTINUE=1 resumes on the work volume a failed run left behind, skipping
# stages that already built (SKIP_STAGES, default stage0 stage1). CLEAN=1
# makes the stages that do run start again from the previous stage's rootfs.
CONTINUE="${CONTINUE:-0}"
if [ "$CONTINUE" = 1 ]; then
	for s in ${SKIP_STAGES:-stage0 stage1}; do touch "$PI_GEN/$s/SKIP"; done
fi

# Portal binary and unit.
make -C "$REPO/edge/portal" build-arm
cp "$REPO/edge/portal/out/kiosk-portal" "$PI_GEN/stage-kiosk/03-portal/files/"
cp "$REPO/edge/portal/deploy/kiosk-portal.service" "$PI_GEN/stage-kiosk/03-portal/files/"

# Agent binary and unit.
make -C "$REPO/edge/agent" build-arm
cp "$REPO/edge/agent/out/kiosk-agent" "$PI_GEN/stage-kiosk/05-agent/files/"
cp "$REPO/edge/agent/deploy/kiosk-agent.service" "$REPO/edge/agent/deploy/kiosk-agent.path" "$PI_GEN/stage-kiosk/05-agent/files/"

# Config. Holds the dev password. .dockerignore keeps it out of the pi-gen
# Docker image; it is bind-mounted into the container instead. (Not -c: its
# path rewrite needs GNU sed.)
CONFIG="$PI_GEN/config"
echo config >> "$PI_GEN/.dockerignore"
trap 'rm -f "$CONFIG"' EXIT
umask 077
{
	cat "$HERE/config/common" "$HERE/config/$VARIANT"
	echo "STAGE_LIST=\"stage0 stage1 stage-kiosk\""
	if [ "$CONTINUE" = 1 ]; then echo "CLEAN=1"; fi
	if [ "$VARIANT" = dev ]; then
		# Serial console login uses PI_PASSWORD from the repo-root .env.
		PI_PASSWORD="$(sed -n 's/^PI_PASSWORD=//p' "$REPO/.env" 2>/dev/null || true)"
		[ -n "$PI_PASSWORD" ] || { echo "PI_PASSWORD missing from $REPO/.env" >&2; exit 1; }
		PUBKEY="${KIOSK_SSH_PUBKEY:-$(cat "$HOME"/.ssh/id_ed25519.pub 2>/dev/null || cat "$HOME"/.ssh/id_rsa.pub)}"
		printf 'FIRST_USER_PASS=%q\n' "$PI_PASSWORD"
		printf 'PUBKEY_SSH_FIRST_USER=%q\n' "$PUBKEY"
	else
		# Published default for console/serial login (admin / kiosk). The
		# management backend replaces it after adoption via
		# /data/admin/password-hash (see edge/image/AGENTS.md).
		printf 'FIRST_USER_PASS=%q\n' "${KIOSK_DEFAULT_PASSWORD:-kiosk}"
	fi
} > "$CONFIG"
umask 022

cd "$PI_GEN"
# A failed run leaves its container behind; pi-gen refuses to start then,
# unless CONTINUE=1 reuses it.
if [ "$CONTINUE" != 1 ]; then
	docker rm -v "lcdcr-pigen-$VARIANT" >/dev/null 2>&1 || true
elif docker inspect "lcdcr-pigen-$VARIANT" >/dev/null 2>&1; then
	# Its deploy volume still holds earlier images, which build-docker.sh
	# would copy out again (about 2 GB each).
	docker run --rm --volumes-from "lcdcr-pigen-$VARIANT" pi-gen \
		sh -c 'rm -f /pi-gen/deploy/*.img /pi-gen/deploy/*.info /pi-gen/deploy/*.os.json'
fi
CONTAINER_NAME="lcdcr-pigen-$VARIANT" CONTINUE="$CONTINUE" PRESERVE_CONTAINER="${PRESERVE_CONTAINER:-0}" \
	PIGEN_DOCKER_OPTS="--volume $CONFIG:/pi-gen/config:ro" ./build-docker.sh

# Move this variant's image out of pi-gen's deploy/ into the repo's dist/.
OUT="$REPO/dist/image/$VARIANT"
rm -rf "$OUT"
mkdir -p "$OUT"
mv "$PI_GEN"/deploy/*-"$VARIANT".* "$OUT/"
# A reused (CONTINUE) container's deploy volume still holds older images:
# keep only the newest.
NEWEST="$(basename "$(ls "$OUT"/*-"$VARIANT".img | sort | tail -1)" .img)"
for f in "$OUT"/*-"$VARIANT".*; do
	case "$(basename "$f")" in "$NEWEST".*) ;; *) rm -f "$f" ;; esac
done
cp "$PI_GEN"/deploy/build.log "$PI_GEN"/deploy/build-docker.log "$OUT/"
ls -l "$OUT"
