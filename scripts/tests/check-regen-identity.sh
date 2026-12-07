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
# expect <case> <exit> <text the output must hold, or empty>
expect() {
	local out rc=0
	out="$("$check" "$repo/shop" 2>&1)" || rc=$?
	if [ "$rc" != "$2" ] || { [ -n "$3" ] && ! grep -qF -- "$3" <<<"$out"; }; then
		echo "FAIL $1: exit $rc (want $2), output must hold '$3':"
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

fresh ignored
mkdir -p "$repo/shop/bin" && printf 'x\n' > "$repo/shop/bin/app"
expect "a new file git ignores" 0 "is what is committed"

fresh elsewhere
printf 'changed\n' > "$repo/other/README"
expect "a change outside the example" 0 "is what is committed"

fresh lockfield
cp "$fixtures/other-field.yaml" "$repo/shop/w17/lock.yaml"
expect "another lock field" 1 "lock field: sdk_version"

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

fresh broken
printf 'a: [\n' > "$repo/shop/w17/lock.yaml"
expect "a lock that does not parse" 2 "could not compare"

if [ "$failures" -ne 0 ]; then
	echo "check-regen-identity tests: $failures failed" >&2
	exit 1
fi
echo "check-regen-identity tests: all passed"
