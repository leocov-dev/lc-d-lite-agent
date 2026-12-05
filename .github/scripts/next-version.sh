#!/usr/bin/env bash
# Print the next release version (MAJOR.MINOR.PATCH, no "v") from the
# Conventional Commits since the last vX.Y.Z tag reachable from HEAD.
#   type!: or a "BREAKING CHANGE:" footer  -> major
#   feat:                                  -> minor
#   anything else                          -> patch
# No earlier tag: counts from 0.0.0. No commits since the tag: prints nothing.
# Needs full history and tags (actions/checkout with fetch-depth: 0).
set -euo pipefail

last=$(git describe --tags --abbrev=0 --match 'v[0-9]*.[0-9]*.[0-9]*' 2>/dev/null || true)
if [ -n "$last" ]; then
	range="$last..HEAD"
	base="${last#v}"
else
	range="HEAD"
	base="0.0.0"
fi

[ -n "$(git rev-list "$range")" ] || exit 0

bump=patch
while IFS= read -r -d $'\x1e' msg; do
	msg="${msg#$'\n'}" # git log separates records with a newline
	subject="${msg%%$'\n'*}"
	if [[ "$subject" =~ ^[a-zA-Z]+(\([^\)]*\))?!: ]] || grep -qE '^BREAKING[ -]CHANGE:' <<<"$msg"; then
		bump=major
		break
	fi
	if [[ "$subject" =~ ^feat(\([^\)]*\))?: ]]; then
		bump=minor
	fi
done < <(git log --format='%B%x1e' "$range")

IFS=. read -r major minor patch <<<"$base"
case "$bump" in
	major) major=$((major + 1)); minor=0; patch=0 ;;
	minor) minor=$((minor + 1)); patch=0 ;;
	patch) patch=$((patch + 1)) ;;
esac

# The agent sends MAJOR.MM to DAKboard: minor must stay below 100.
if [ "$minor" -gt 99 ]; then
	echo "minor version $minor exceeds 99 (DAKboard release is MAJOR.MM); bump major" >&2
	exit 1
fi

echo "$major.$minor.$patch"
