#!/usr/bin/env bash
# Tests scripts/check-regen-identity.sh against throwaway repositories: one
# example is committed, "regenerated" by editing its tree, and checked.
# Needs git and go (CI runs it in the golang image): the lock comparer is
# built once and handed to the check through REGEN_IDENTITY_BIN.
set -euo pipefail
root="$(cd "$(dirname "$0")/../.." && pwd)"
check="$root/scripts/check-regen-identity.sh"
fixtures="$root/scripts/regen-identity/testdata"

work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT
(cd "$root/scripts/regen-identity" && CGO_ENABLED=0 go build -o "$work/regen-identity" .)
export REGEN_IDENTITY_BIN="$work/regen-identity"

fresh() {
	repo="$work/repo-$1"
	mkdir -p "$repo/shop/w17" "$repo/shop/w17/services" "$repo/other"
	cp "$fixtures/committed.yaml" "$repo/shop/w17/lock.yaml"
	printf 'bin/\n' > "$repo/shop/.gitignore"
	printf 'generated\n' > "$repo/shop/w17/services/main.go"
	printf 'another example\n' > "$repo/other/README"
	git -C "$repo" init -q
	git -C "$repo" -c user.name=test -c user.email=test@example.invalid add -A
	git -C "$repo" -c user.name=test -c user.email=test@example.invalid commit -q -m fixture
}

failures=0
# envs: extra environment for the check (VAR=value words), empty by default.
envs=()
# expect <case> <exit> <text the output must hold, or empty> [<text it must not hold>]
expect() {
	local out rc=0
	out="$(env "${envs[@]}" "$check" "$repo/shop" 2>&1)" || rc=$?
	if [ "$rc" != "$2" ] || { [ -n "$3" ] && ! grep -qF -- "$3" <<<"$out"; } ||
		{ [ -n "${4:-}" ] && grep -qF -- "$4" <<<"$out"; }; then
		echo "FAIL $1: exit $rc (want $2), output must hold '$3' and not '${4:-}':"
		printf '%s\n' "$out" | sed 's/^/    /'
		failures=$((failures + 1))
	else
		echo "ok   $1"
	fi
}

fresh unchanged
expect "nothing changed" 0 "is what is committed"

fresh identity
cp "$fixtures/identity-only.yaml" "$repo/shop/w17/lock.yaml"
expect "only the console's identity fields changed" 0 "allowed: signature.key_id"

fresh projectid
cp "$fixtures/other-project-id.yaml" "$repo/shop/w17/lock.yaml"
expect "the project id, which codegen never writes" 1 "lock field: project_id"

fresh w17url
cp "$fixtures/other-w17-url.yaml" "$repo/shop/w17/lock.yaml"
expect "the console address, which codegen never writes" 1 "lock field: w17_url"

fresh ignored
mkdir -p "$repo/shop/bin" && printf 'x\n' > "$repo/shop/bin/app"
expect "a new file git ignores" 0 "is what is committed"

fresh elsewhere
printf 'changed\n' > "$repo/other/README"
expect "a change outside the example" 0 "is what is committed"

fresh lockfield
cp "$fixtures/other-field.yaml" "$repo/shop/w17/lock.yaml"
expect "another lock field" 1 "lock field: sdk_version"
expect "a failure names its likely causes" 1 "Likely causes, and the fix for each:"
expect "a failure names a signing key rotation" 1 "rotated its signing key"

fresh alg
cp "$fixtures/other-alg.yaml" "$repo/shop/w17/lock.yaml"
expect "the signature's alg" 1 "lock field: signature.alg"

fresh extra
printf 'new\n' > "$repo/shop/w17/services/extra.go"
expect "an extra file" 1 "file: shop/w17/services/extra.go (new)"

fresh gitignore
printf 'bin/\nsrcgo/gen/\n' > "$repo/shop/.gitignore"
expect "a different .gitignore" 1 "file: shop/.gitignore (changed)"

fresh generated
printf 'generated differently\n' > "$repo/shop/w17/services/main.go"
expect "a generated file changed" 1 "file: shop/w17/services/main.go (changed)"

fresh deleted
git -C "$repo" rm -q shop/w17/services/main.go
git -C "$repo" reset -q
expect "a generated file deleted" 1 "file: shop/w17/services/main.go (deleted)"

fresh both
cp "$fixtures/identity-only.yaml" "$repo/shop/w17/lock.yaml"
printf 'new\n' > "$repo/shop/extra.txt"
expect "identity fields and an extra file" 1 "file: shop/extra.txt (new)"

fresh lockmode
chmod +x "$repo/shop/w17/lock.yaml"
expect "the lock's mode alone" 1 "file: shop/w17/lock.yaml (mode)"

fresh lockmodeidentity
cp "$fixtures/identity-only.yaml" "$repo/shop/w17/lock.yaml"
chmod +x "$repo/shop/w17/lock.yaml"
expect "the lock's mode and its identity fields" 1 "file: shop/w17/lock.yaml (mode)"

fresh filemode
chmod +x "$repo/shop/w17/services/main.go"
expect "a generated file's mode alone" 1 "file: shop/w17/services/main.go (mode)"

fresh rename
git -C "$repo" mv shop/w17/services/main.go shop/w17/services/moved.go
printf 'new\n' > "$repo/shop/extra.txt"
expect "a staged rename" 1 "file: shop/w17/services/moved.go (renamed from shop/w17/services/main.go)"
# The rename's second record is the path it came from, not an entry of its own.
expect "a rename's source is not an entry" 1 "file: shop/extra.txt (new)" "file: shop/w17/services/main.go ("

fresh broken
printf 'a: [\n' > "$repo/shop/w17/lock.yaml"
expect "a lock that does not parse" 2 "could not compare"
expect "a lock that does not parse is not worth a re-run" 2 "A re-run gives the same result" "run the job again"

# The comparer is built in a step of its own; when that fails, a changed lock
# cannot be compared, which is never reported as a divergence.
fresh nocomparer
cp "$fixtures/identity-only.yaml" "$repo/shop/w17/lock.yaml"
envs=(REGEN_IDENTITY_BIN="$work/not-built")
expect "a comparer that was not built" 3 "could not compare" "does not reproduce"
expect "a comparer that was not built is worth a re-run" 3 "run the job again"
fresh nocomparerunchanged
expect "no comparer, and no lock to compare" 0 "is what is committed"

mkdir -p "$work/broken-bin"
printf '#!/bin/sh\nexit 7\n' > "$work/broken-bin/regen-identity"
chmod +x "$work/broken-bin/regen-identity"
fresh comparercrash
cp "$fixtures/identity-only.yaml" "$repo/shop/w17/lock.yaml"
envs=(REGEN_IDENTITY_BIN="$work/broken-bin/regen-identity")
expect "a comparer that fails" 3 "the lock comparer failed (exit 7)" "does not reproduce"

# Without REGEN_IDENTITY_BIN the check builds the comparer itself, through
# build-regen-identity.sh; a docker that always fails stands for a module
# proxy that is down.
mkdir -p "$work/no-docker"
printf '#!/bin/sh\nexit 1\n' > "$work/no-docker/docker"
chmod +x "$work/no-docker/docker"
fresh buildfails
cp "$fixtures/identity-only.yaml" "$repo/shop/w17/lock.yaml"
envs=(PATH="$work/no-docker:$PATH" REGEN_IDENTITY_BIN= REGEN_IDENTITY_RETRY_SLEEP=0)
expect "a comparer that does not build" 3 "the lock comparer did not build" "does not reproduce"
expect "the build is tried three times" 3 "attempt 3 of 3 failed"
envs=()

if [ "$failures" -ne 0 ]; then
	echo "check-regen-identity tests: $failures failed" >&2
	exit 1
fi
echo "check-regen-identity tests: all passed"
