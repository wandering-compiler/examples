#!/usr/bin/env bash
# build-regen-identity.sh <output> — build the lock comparer that
# check-regen-identity.sh runs (scripts/regen-identity) into <output>: a static
# Linux binary, built with Go in a container as every Go in this repository
# is.
#
# Tried three times: its one module comes from a proxy, and a network blip
# must not read as anything about the example. Exit 0: built. Anything else:
# not built, and check-regen-identity.sh then says it could not compare,
# never that the example differs.
#
# REGEN_IDENTITY_RETRY_SLEEP is the pause between attempts in seconds (10;
# the script's own test sets 0).
set -euo pipefail

out="${1:?usage: build-regen-identity.sh <output binary>}"
here="$(cd "$(dirname "$0")" && pwd)"
mkdir -p "$(dirname "$out")"
outdir="$(cd "$(dirname "$out")" && pwd)"
base="$(basename "$out")"
image="golang:$(tr -d '[:space:]' < "$here/../go.version")"
pause="${REGEN_IDENTITY_RETRY_SLEEP:-10}"

for attempt in 1 2 3; do
	if docker run --rm -u "$(id -u):$(id -g)" -e HOME=/tmp -e GOWORK=off -e CGO_ENABLED=0 -e GOPROXY -e GODEBUG \
		-v "$here/regen-identity:/src:ro" -v "$outdir:/out" -w /src "$image" \
		go build -o "/out/$base" .; then
		exit 0
	fi
	echo "build-regen-identity: attempt $attempt of 3 failed" >&2
	if [ "$attempt" != 3 ]; then
		sleep "$pause"
	fi
done
exit 1
