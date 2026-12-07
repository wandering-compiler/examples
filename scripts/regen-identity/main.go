// regen-identity compares a committed w17/lock.yaml with the one the hosted
// console's codegen left behind, and fails on any difference outside the
// fields codegen stamps about the console that ran it.
//
// The examples are generated and signed by two consoles: the platform CI's
// regenerate-e2e uses a console built from the platform commit (its own key),
// and this repository's `released` job uses the hosted one. Both must produce
// the same project. In the lock, codegen changes exactly this between them
// (SignLockForPlacement in the platform's codegen service):
//
//	signature.key_id, signature.body   the key that signed, and its signature
//	org_id, org_slug                   the project's organization on that console
//
// project_id and w17_url are not on the list: only `w17ctl init` and
// `w17ctl project register` write them, never codegen, so a codegen that
// changed them is a defect this must catch. signature.alg follows the lock's
// format, which the project's codegen pin selects, so two consoles writing one
// project agree on it. Every other field (the pins, the slug `project`, the
// connections, the targets) is the project itself.
//
// Both lock formats are YAML documents with these keys at the top level (v1
// and v2 differ elsewhere: lock-format.md in the platform repository), and a
// JSON document is YAML too, so one decoder reads all of them. The comparison
// is of content: a rewrite that keeps every value is the same lock.
//
// Usage: regen-identity <committed lock> <regenerated lock>
// Either may be "-", standard input.
// Exit 0: only the fields above differ (each is listed). Exit 1: something
// else differs (each path is listed). Exit 2: a file could not be read.
package main

import (
	"fmt"
	"io"
	"os"
	"reflect"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// allowed are the lock fields codegen on a different console writes
// differently, as dotted paths from the document root.
var allowed = []string{
	"org_id",
	"org_slug",
	"signature.body",
	"signature.key_id",
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) != 2 {
		fmt.Fprintln(stderr, "usage: regen-identity <committed lock> <regenerated lock>")
		return 2
	}
	before, err := load(args[0])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	after, err := load(args[1])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	identity, other := compare(before, after)
	for _, p := range identity {
		fmt.Fprintf(stdout, "allowed: %s (the console's own)\n", p)
	}
	for _, p := range other {
		fmt.Fprintf(stdout, "differs: %s\n", p)
	}
	if len(other) > 0 {
		return 1
	}
	return 0
}

func load(path string) (any, error) {
	var b []byte
	var err error
	if path == "-" {
		b, err = io.ReadAll(os.Stdin)
	} else {
		b, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, err
	}
	var doc any
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("%s: not a lock (YAML or JSON): %w", path, err)
	}
	if _, ok := doc.(map[string]any); !ok {
		return nil, fmt.Errorf("%s: not a lock: the document is not a mapping", path)
	}
	return doc, nil
}

// compare returns the differing paths, split into the allowed ones and the
// rest, each sorted.
func compare(before, after any) (identity, other []string) {
	var all []string
	diff("", before, after, &all)
	for _, p := range all {
		if isAllowed(p) {
			identity = append(identity, p)
		} else {
			other = append(other, p)
		}
	}
	return identity, other
}

func isAllowed(path string) bool {
	for _, a := range allowed {
		if path == a {
			return true
		}
	}
	return false
}

// diff appends every path at which a and b differ. A mapping or a list that
// exists on both sides is descended into, so a change is reported at the
// deepest path that names it: `signature.alg`, never `signature`.
func diff(path string, a, b any, out *[]string) {
	am, aok := a.(map[string]any)
	bm, bok := b.(map[string]any)
	if aok && bok {
		keys := map[string]bool{}
		for k := range am {
			keys[k] = true
		}
		for k := range bm {
			keys[k] = true
		}
		sorted := make([]string, 0, len(keys))
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		for _, k := range sorted {
			av, ain := am[k]
			bv, bin := bm[k]
			p := join(path, k)
			if ain != bin {
				*out = append(*out, p)
				continue
			}
			diff(p, av, bv, out)
		}
		return
	}
	al, aok := a.([]any)
	bl, bok := b.([]any)
	if aok && bok && len(al) == len(bl) {
		for i := range al {
			diff(fmt.Sprintf("%s[%d]", path, i), al[i], bl[i], out)
		}
		return
	}
	if !reflect.DeepEqual(a, b) {
		*out = append(*out, path)
	}
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return strings.Join([]string{path, key}, ".")
}
