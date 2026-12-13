package toolcheck

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ciVars are the variables GitHub Actions sets that scripts/changed-files.sh reads. Tests remove
// them from the inherited environment and set them only as a case says.
var ciVars = []string{"GITHUB_ACTIONS=", "GITHUB_EVENT_NAME=", "GITHUB_BASE_REF="}

// withoutCI returns env without the variables in ciVars.
func withoutCI(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		return slices.ContainsFunc(ciVars, func(p string) bool { return strings.HasPrefix(kv, p) })
	})
}

// plantRepo writes files into root, commits them as the base, and points origin/<baseRef> at
// that commit unless baseRef is "".
func plantRepo(t *testing.T, root, baseRef string, files map[string]string) {
	t.Helper()
	plant(t, root, files)
	gitIn(t, root, "init", "-q")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "base")
	if baseRef != "" {
		gitIn(t, root, "update-ref", "refs/remotes/origin/"+baseRef, "HEAD")
	}
}

// TestChangedFiles (merge-gate › "How the changed files are found"): scripts/changed-files.sh
// prints the changed files one per line, or exits 3 with its reason on standard error when every
// test must run. The expected lists are written out by hand.
func TestChangedFiles(t *testing.T) {
	for _, tc := range []struct {
		name    string
		baseRef string
		change  func(t *testing.T, root string)
		env     []string
		// want is the sorted list printed on exit 0; wantAll is a fragment of the reason on exit 3.
		want    []string
		wantAll string
	}{
		{name: "nothing changed", baseRef: "main"},
		{
			name:    "a committed, an uncommitted and an untracked file",
			baseRef: "main",
			change: func(t *testing.T, root string) {
				plant(t, root, map[string]string{"a/a.go": "package a // edited\n"})
				gitIn(t, root, "commit", "-q", "-am", "change")
				plant(t, root, map[string]string{"README.md": "# edited\n", "b/new.go": "package b\n"})
			},
			want: []string{"README.md", "a/a.go", "b/new.go"},
		},
		{
			name:    "a rename names both paths",
			baseRef: "main",
			change: func(t *testing.T, root string) {
				if err := os.MkdirAll(filepath.Join(root, "c"), 0o755); err != nil {
					t.Fatal(err)
				}
				gitIn(t, root, "mv", "a/a.go", "c/a.go")
				gitIn(t, root, "commit", "-q", "-m", "move")
			},
			want: []string{"a/a.go", "c/a.go"},
		},
		{
			// git quotes a path with a byte outside ASCII unless core.quotePath is off; the list
			// must name the file as it is on disk, committed or untracked.
			name:    "paths outside ASCII",
			baseRef: "main",
			change: func(t *testing.T, root string) {
				plant(t, root, map[string]string{"a/café.go": "package a // edited\n"})
				gitIn(t, root, "commit", "-q", "-am", "change")
				plant(t, root, map[string]string{"configs/alert-α.yml": "x\n"})
			},
			want: []string{"a/café.go", "configs/alert-α.yml"},
		},
		{
			// A name git must quote even then (a tab here) cannot be matched safely: every test runs.
			name:    "a path git quotes",
			baseRef: "main",
			change: func(t *testing.T, root string) {
				plant(t, root, map[string]string{"a/ta\tb.go": "package a\n"})
			},
			wantAll: "quotes",
		},
		{name: "no origin/main", wantAll: "no merge base"},
		{
			name:    "a CI push",
			baseRef: "main",
			env:     []string{"GITHUB_ACTIONS=true", "GITHUB_EVENT_NAME=push"},
			wantAll: "push",
		},
		{
			name:    "an unknown CI event",
			baseRef: "main",
			env:     []string{"GITHUB_ACTIONS=true", "GITHUB_EVENT_NAME=workflow_dispatch"},
			wantAll: "workflow_dispatch",
		},
		{
			// origin/main is absent, so a list shows the base was origin/$GITHUB_BASE_REF; the untracked
			// file is left out, as in CI.
			name:    "a CI pull request",
			baseRef: "release",
			change: func(t *testing.T, root string) {
				plant(t, root, map[string]string{"docs/testing.md": "# Testing\n", "docs/naïve.md": "# x\n"})
				gitIn(t, root, "add", ".")
				gitIn(t, root, "commit", "-q", "-m", "change")
				plant(t, root, map[string]string{"untracked.md": "x\n"})
			},
			env:  []string{"GITHUB_ACTIONS=true", "GITHUB_EVENT_NAME=pull_request", "GITHUB_BASE_REF=release"},
			want: []string{"docs/naïve.md", "docs/testing.md"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := copyScript(t, "changed-files.sh")
			plantRepo(t, root, tc.baseRef, map[string]string{"a/a.go": "package a\n", "a/café.go": "package a\n", "README.md": "# m\n"})
			if tc.change != nil {
				tc.change(t, root)
			}
			out, status := runIn(t, root, append(withoutCI(os.Environ()), tc.env...), "changed-files.sh")
			if tc.wantAll != "" {
				if status != 3 || !strings.Contains(out, tc.wantAll) {
					t.Fatalf("exit %d, want 3 with a reason containing %q\n%s", status, tc.wantAll, out)
				}
				return
			}
			if status != 0 {
				t.Fatalf("exit %d, want 0\n%s", status, out)
			}
			got := strings.Fields(out)
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Errorf("changed files %q, want %q", got, tc.want)
			}
		})
	}
}
