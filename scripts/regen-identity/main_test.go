package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	everyAllowed := []string{
		"allowed: org_id (the console's own)",
		"allowed: org_slug (the console's own)",
		"allowed: signature.body (the console's own)",
		"allowed: signature.key_id (the console's own)",
	}
	cases := []struct {
		name     string
		before   string
		after    string
		code     int
		differs  []string
		allowedL []string
	}{
		{name: "unchanged", before: "committed.yaml", after: "committed.yaml", code: 0},
		{name: "identity only", before: "committed.yaml", after: "identity-only.yaml", code: 0, allowedL: everyAllowed},
		{name: "v2, JSON against YAML", before: "v2-committed.json", after: "v2-regenerated.yaml", code: 0, allowedL: everyAllowed},
		{name: "another field", before: "committed.yaml", after: "other-field.yaml", code: 1, differs: []string{"differs: sdk_version"}, allowedL: everyAllowed},
		{name: "the signature's alg", before: "committed.yaml", after: "other-alg.yaml", code: 1, differs: []string{"differs: signature.alg"}, allowedL: everyAllowed},
		{name: "the project slug", before: "committed.yaml", after: "other-project.yaml", code: 1, differs: []string{"differs: project"}, allowedL: everyAllowed},
		{name: "a nested field", before: "committed.yaml", after: "other-nested.yaml", code: 1, differs: []string{"differs: connections[0].target_migration_id"}, allowedL: everyAllowed},
		// Codegen never writes these two (only init and project register
		// do), so a run that changed them is a defect, not the console.
		{name: "the project id", before: "committed.yaml", after: "other-project-id.yaml", code: 1, differs: []string{"differs: project_id"}, allowedL: everyAllowed},
		{name: "the console address", before: "committed.yaml", after: "other-w17-url.yaml", code: 1, differs: []string{"differs: w17_url"}, allowedL: everyAllowed},
		{name: "a dropped field", before: "committed.yaml", after: "dropped-field.yaml", code: 1, differs: []string{"differs: codegen_version"}, allowedL: everyAllowed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := run([]string{filepath.Join("testdata", c.before), filepath.Join("testdata", c.after)}, &out, &errOut)
			if code != c.code {
				t.Fatalf("exit %d, want %d\nstdout:\n%s\nstderr:\n%s", code, c.code, out.String(), errOut.String())
			}
			var gotAllowed, gotDiffers []string
			for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
				switch {
				case strings.HasPrefix(l, "allowed: "):
					gotAllowed = append(gotAllowed, l)
				case strings.HasPrefix(l, "differs: "):
					gotDiffers = append(gotDiffers, l)
				}
			}
			if !reflect.DeepEqual(gotAllowed, c.allowedL) {
				t.Errorf("allowed lines %q, want %q", gotAllowed, c.allowedL)
			}
			if !reflect.DeepEqual(gotDiffers, c.differs) {
				t.Errorf("differs lines %q, want %q", gotDiffers, c.differs)
			}
		})
	}
}

func TestRunRefusesWhatIsNotALock(t *testing.T) {
	dir := t.TempDir()
	list := filepath.Join(dir, "list.yaml")
	if err := os.WriteFile(list, []byte("- a\n- b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(dir, "broken.yaml")
	if err := os.WriteFile(broken, []byte("a: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{list, broken, filepath.Join(dir, "missing.yaml")} {
		var out, errOut bytes.Buffer
		if code := run([]string{filepath.Join("testdata", "committed.yaml"), f}, &out, &errOut); code != 2 {
			t.Errorf("%s: exit %d, want 2 (stderr %q)", f, code, errOut.String())
		}
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"one"}, &out, &errOut); code != 2 {
		t.Errorf("one argument: exit %d, want 2", code)
	}
}
