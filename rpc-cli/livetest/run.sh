#!/usr/bin/env bash
# Runs the generated e2e suite against the example's stack (`w17ctl test
# --keep`), then, on the same stack, what no scenario can say:
#
#   1. the public gRPC surface lists exactly the three public services, and
#      not CountJobs, which no pick names (a scenario calls a method; it
#      cannot assert that one is NOT served);
#   2. JobRead is listed under its second name too, acme.ops.v1.JobRead, and
#      no undeclared name is (the suite calls each method under one name,
#      the contract's);
#   3. ops-gateway-ctl, which has only the public surface, runs `job get`
#      and has no `job count` — no image carries it, it is built from its own
#      module (w17/services/ops-ctl), and the suite runs the CLI an image
#      carries;
#   4. both binaries report the declared version and description — root
#      flags, which are no method (ops-gateway-cli is built from its cmd/
#      for this alone; the suite runs its commands in ops-gateway's image).
#
# The suite (w17/e2e/ops/tests/) covers the rest of what this script used to:
# the RPC surface's methods under their public services, a seeded row
# through it, and ops-gateway's CLI — `job count` by hand and as its
# schedule runs it, with the run's record (tests/schedule/).
#
#   livetest/run.sh            # from the example's root, after `w17ctl codegen`
#   KEEP=1 livetest/run.sh     # leave the stack running afterwards
set -euo pipefail
cd "$(dirname "$0")/.."

project="rpc-cli-live-$$"
grpcurl_image="fullstorydev/grpcurl:v1.9.3"
seed_id=710001
seed_name="seed reindex"

# ops-gateway-ctl builds from the source tree with the go.work beside this
# script, whose module paths may reach above the example (an example checked
# out inside a larger tree); the build container mounts the tree the example
# sits in.
top="$(git rev-parse --show-toplevel 2>/dev/null || pwd)"
rel="$(realpath --relative-to="$top" "$PWD")"
bin="$PWD/bin/livetest"

cleanup() {
  if [ -z "${KEEP:-}" ]; then docker compose -p "$project" down -v >/dev/null 2>&1 || true; fi
}
trap cleanup EXIT

fail() { echo "FAILED: $*" >&2; exit 1; }

# A bind mount of a directory that does not exist is created by the Docker
# daemon, owned by root; the storage service mounts the dev certificates
# from here.
mkdir -p w17/certs/dev.local

echo "==> the generated suite (REST-less: rpc, cli, schedule)"
w17ctl test --keep --project "$project"

gateway="$(docker compose -p "$project" ps -q ops-gateway)"
[ -n "$gateway" ] || fail "no ops-gateway container"
network="$(docker inspect -f '{{range $name, $_ := .NetworkSettings.Networks}}{{$name}}{{end}}' "$gateway")"
grpcurl() { docker run --rm --network "$network" "$grpcurl_image" -plaintext "$@"; }
surface="ops-gateway:8082"

echo "==> the public services, and no CountJobs"
services="$(grpcurl "$surface" list)"
printf '%s\n' "$services" | sed 's/^/    /'
for want in w17lock.ops.rpc.JobRead w17lock.ops.rpc.JobAdmin w17lock.ops.rpc.JobMutation acme.ops.v1.JobRead; do
  grep -qx "$want" <<<"$services" || fail "$want is not served"
done
grep -qx acme.ops.v1.JobAdmin <<<"$services" && fail "acme.ops.v1.JobAdmin is served, and nothing declares it"
for svc in w17lock.ops.rpc.JobRead w17lock.ops.rpc.JobAdmin w17lock.ops.rpc.JobMutation; do
  if grpcurl "$surface" list "$svc" | grep -q CountJobs; then
    fail "$svc serves CountJobs, which no pick names"
  fi
done
grpcurl "$surface" list w17lock.ops.rpc.JobMutation | grep -q CreateJob && fail "JobMutation serves CreateJob as well as JobAdmin"

echo "==> building ops-gateway-ctl (and ops-gateway-cli, for its root flags)"
mkdir -p "$bin"
docker run --rm -u "$(id -u):$(id -g)" -e HOME=/tmp -e GOFLAGS=-buildvcs=false -e CGO_ENABLED=0 -e GOPROXY -e GODEBUG \
  -v "$top:/w" -w "/w/$rel/w17/services/ops-ctl" golang:1.27 \
  go build -o "/w/$rel/bin/livetest/ops-gateway-ctl" ./cmd/ops-gateway-ctl
docker run --rm -u "$(id -u):$(id -g)" -e HOME=/tmp -e GOFLAGS=-buildvcs=false -e CGO_ENABLED=0 -e GOPROXY -e GODEBUG \
  -v "$top:/w" -w "/w/$rel/w17/services/ops-gateway" golang:1.27 \
  go build -o "/w/$rel/bin/livetest/ops-gateway-cli" ./cmd/ops-gateway-cli
run() { docker run --rm --network "$network" -v "$bin:/bin-livetest:ro" "$@"; }

echo "==> ops-gateway-ctl job get $seed_id (through the public surface)"
out="$(run -e OPS_GATEWAY_GATEWAY_ADDR="$surface" alpine /bin-livetest/ops-gateway-ctl job get "$seed_id" 2>&1)" \
  || fail "ops-gateway-ctl job get failed: $out"
grep -q "$seed_name" <<<"$out" || fail "ops-gateway-ctl job get did not return the seeded row: $out"

echo "==> ops-gateway-ctl has no job count"
if out="$(run -e OPS_GATEWAY_GATEWAY_ADDR="$surface" alpine /bin-livetest/ops-gateway-ctl job count 2>&1)"; then
  fail "ops-gateway-ctl ran job count, which has no public method to call: $out"
fi
echo "    refused: $(head -1 <<<"$out")"

echo "==> the declared version and description"
for b in ops-gateway-cli ops-gateway-ctl; do
  out="$(run alpine sh -c "/bin-livetest/$b --version; /bin-livetest/$b --help" 2>&1 || true)"
  grep -q "$b v1" <<<"$out" || fail "$b --version does not report v1: $out"
  grep -q "Operator CLI for the ops domain" <<<"$out" || fail "$b --help does not print the description: $out"
done

echo "==> ok"
