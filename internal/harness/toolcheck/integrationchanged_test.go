package toolcheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// integrationModule is a planted module: integration package b reaches library a through c,
// integration package d reaches nothing, integration package g reaches integration package f, and docs/
// holds no Go file.
var integrationModule = map[string]string{
	".gitignore": "coverage/\n",
	"go.mod":     "module example.com/m\n\ngo 1.22\n",
	"a/a.go":     "package a\n\nvar X = 1\n",
	"c/c.go":     "package c\n\nimport \"example.com/m/a\"\n\nvar Y = a.X\n",
	"b/b_integration_test.go": integrationLine + "package b\n\nimport (\n\t\"testing\"\n\n\t\"example.com/m/c\"\n)\n\n" +
		"func TestB(t *testing.T) { _ = c.Y }\n",
	"d/d.go":                  "package d\n",
	"d/d_integration_test.go": integrationLine + "package d\n\nimport \"testing\"\n\nfunc TestD(t *testing.T) {}\n",
	"d/testdata/x.json":       "{}\n",
	"docs/x.md":               "# x\n",
	// A file whose name git quotes by default.
	"a/café.go": "package a\n\nconst Z = 1\n",
	// A folder whose name ends in _test: package e, and its external test package e_test.
	"e_test/e.go":                  "package e\n",
	"e_test/e_integration_test.go": integrationLine + "package e_test\n\nimport \"testing\"\n\nfunc TestE(t *testing.T) {}\n",
	"f/f.go":                       "package f\n\nvar X = 1\n",
	"f/f_test.go":                  "package f\n\nimport \"testing\"\n\nfunc TestUnit(t *testing.T) {}\n",
	"f/f_integration_test.go":      integrationLine + "package f\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {}\n",
	"g/g_integration_test.go": integrationLine + "package g\n\nimport (\n\t\"testing\"\n\n\t\"example.com/m/f\"\n)\n\n" +
		"func TestG(t *testing.T) { _ = f.X }\n",
}

// runAllPaths is integration-test-runner › "Changes the import graph cannot see run every integration
// test", written out by hand: a file at each path, or under each folder, runs every package.
var runAllPaths = []string{
	"go.mod", "go.sum", ".task-version", "Taskfile.yml", ".github/workflows/ci.yml",
	"internal/harness/natsfixture/nats-image", "scripts/verify.sh", "scripts/test-pkgs.sh", "scripts/tree-state.sh",
	"scripts/cover-check.sh", "scripts/changed-files.sh", "scripts/integration-changed.sh",
	"graph/lexical/testdata/scorecard/known.json", "configs/prometheus/rules/x.yml", "configs/prometheus/alert-α.yml",
}

// TestIntegrationChanged (integration-test-runner › "Integration tests run when a change can reach
// them", "The selection says what it ran", "Changes the import graph cannot see run every integration
// test" and "Every integration test runs when the selection cannot be made"): in the planted module,
// scripts/integration-changed.sh runs task test:integration over exactly the packages a change
// reaches, every package for a path on the list or when it cannot select, and nothing for a change
// no integration package reaches. A stand-in task records its arguments; go list is the real one.
func TestIntegrationChanged(t *testing.T) {
	type tc struct {
		name   string
		change func(t *testing.T, root string)
		env    []string
		// wantTask is the stand-in task's one recorded call; "" means it must not run.
		wantTask string
		want     string
	}
	edit := func(files map[string]string) func(*testing.T, string) {
		return func(t *testing.T, root string) { plant(t, root, files) }
	}
	cases := []tc{
		{
			name: "a library two imports away", change: edit(map[string]string{"a/a.go": "package a\n\nvar X = 2\n"}),
			wantTask: "test:integration -- ./b", want: "integration tests skipped: ./d ./e_test",
		},
		{
			name: "a committed change", change: func(t *testing.T, root string) {
				plant(t, root, map[string]string{"c/c.go": "package c\n\nimport \"example.com/m/a\"\n\nvar Y = a.X + 1\n"})
				gitIn(t, root, "commit", "-q", "-am", "change")
			},
			wantTask: "test:integration -- ./b",
		},
		{
			name: "a test data file", change: edit(map[string]string{"d/testdata/x.json": "[]\n"}),
			wantTask: "test:integration -- ./d",
		},
		{
			name: "two packages", change: edit(map[string]string{"a/a.go": "package a\n\nvar X = 2\n", "d/d.go": "package d // x\n"}),
			wantTask: "test:integration -- ./b ./d",
		},
		{
			name: "a tracked file outside ASCII", change: edit(map[string]string{"a/café.go": "package a\n\nconst Z = 2\n"}),
			wantTask: "test:integration -- ./b",
		},
		{
			name: "an untracked test data file outside ASCII", change: edit(map[string]string{"a/testdata/café.json": "{}\n"}),
			wantTask: "test:integration -- ./b",
		},
		{
			// The folder's own package is e, so a selection that strips _test from it names a ./e
			// that does not exist.
			name: "a package in a folder named like an external test package", change: edit(map[string]string{"e_test/e.go": "package e // x\n"}),
			wantTask: "test:integration -- ./e_test",
		},
		{
			// Go compiles f's test files into no other package, so g, which imports f, is skipped.
			name:     "a test file of an integration package another one imports",
			change:   edit(map[string]string{"f/f_integration_test.go": integrationLine + "package f\n"}),
			wantTask: "test:integration -- ./f", want: "integration tests skipped: ./b ./d ./e_test ./g\n",
		},
		{
			name: "a test file of a package with no integration tests", change: edit(map[string]string{"a/a_test.go": "package a\n"}),
			want: "integration tests skipped: ./b ./d ./e_test ./f ./g\n",
		},
		{
			name: "a deleted test file", change: func(t *testing.T, root string) {
				if err := os.Remove(filepath.Join(root, "f", "f_test.go")); err != nil {
					t.Fatal(err)
				}
			},
			wantTask: "test:integration -- ./f",
		},
		{
			name: "code of an integration package another one imports", change: edit(map[string]string{"f/f.go": "package f\n\nvar X = 2\n"}),
			wantTask: "test:integration -- ./f ./g",
		},
		{
			name:     "a test file and code of one package",
			change:   edit(map[string]string{"f/f.go": "package f\n\nvar X = 2\n", "f/f_test.go": "package f\n"}),
			wantTask: "test:integration -- ./f ./g",
		},
		{
			name:     "a test helper that is not a test file",
			change:   edit(map[string]string{"a/helper.go": "package a\n\nimport \"testing\"\n\nfunc Help(t *testing.T) { t.Helper() }\n"}),
			wantTask: "test:integration -- ./b",
		},
		{
			name: "a CI push", env: []string{"GITHUB_ACTIONS=true", "GITHUB_EVENT_NAME=push"},
			wantTask: "test:integration", want: "push",
		},
		{
			name:     "an import graph that cannot be read",
			change:   edit(map[string]string{"a/a.go": "package a\n\nimport _ \"example.com/m/nosuch\"\n\nvar X = 1\n"}),
			wantTask: "test:integration", want: "import graph",
		},
	}
	for _, p := range runAllPaths {
		// A file already planted (a script, go.mod) gets a blank line appended, so it still works.
		cases = append(cases, tc{name: "run-all path " + p, change: func(t *testing.T, root string) {
			f, err := os.OpenFile(filepath.Join(root, filepath.FromSlash(p)), os.O_APPEND|os.O_WRONLY, 0)
			if os.IsNotExist(err) {
				plant(t, root, map[string]string{p: "x\n"})
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if _, err := f.WriteString("\n"); err != nil {
				t.Fatal(err)
			}
		}, wantTask: "test:integration", want: p})
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := copyScript(t, "integration-changed.sh", "changed-files.sh", "test-pkgs.sh", "tree-state.sh")
			plantRepo(t, root, "main", integrationModule)
			if c.change != nil {
				c.change(t, root)
			}
			out, ran := runIntegrationChanged(t, root, c.env)
			if ran != c.wantTask {
				t.Errorf("task ran with %q, want %q\n%s", ran, c.wantTask, out)
			}
			if !strings.Contains(out, c.want) {
				t.Errorf("output does not contain %q:\n%s", c.want, out)
			}
		})
	}
}

// TestIntegrationChangedRecordsAnEmptySelection (integration-test-runner › "The selection says what it
// ran"): a change no integration package reaches runs no test and records an empty package list
// and the tree's fingerprint, so cover:check accepts the tree.
func TestIntegrationChangedRecordsAnEmptySelection(t *testing.T) {
	root := copyScript(t, "integration-changed.sh", "changed-files.sh", "test-pkgs.sh", "tree-state.sh")
	plantRepo(t, root, "main", integrationModule)
	plant(t, root, map[string]string{"docs/x.md": "# edited\n", "openspec/new.md": "# new\n"})
	out, ran := runIntegrationChanged(t, root, nil)
	if ran != "" {
		t.Fatalf("task ran with %q, want no run\n%s", ran, out)
	}
	if !strings.Contains(out, "integration tests skipped: ./b ./d ./e_test ./f ./g\n") {
		t.Errorf("output does not name every skipped package:\n%s", out)
	}
	pkgs, err := os.ReadFile(filepath.Join(root, "coverage", "integration.pkgs"))
	if err != nil || len(strings.TrimSpace(string(pkgs))) != 0 {
		t.Errorf("coverage/integration.pkgs = %q, %v; want an empty file", pkgs, err)
	}
	tree, err := os.ReadFile(filepath.Join(root, "coverage", "integration.tree"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", filepath.Join(root, "scripts", "tree-state.sh"))
	now, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(tree) != string(now) {
		t.Errorf("coverage/integration.tree = %q, want the tree's fingerprint %q", tree, now)
	}
}

// runIntegrationChanged runs the script in root with a stand-in task and the GitHub variables
// removed, then env added, and returns its output and the task's recorded arguments.
func runIntegrationChanged(t *testing.T, root string, env []string) (string, string) {
	t.Helper()
	log := filepath.Join(t.TempDir(), "task.log")
	full := append(withoutCI(fakeBin(t, map[string]string{"task": fakeTask}, "FAKE_TASK_LOG="+log)), env...)
	out, status := runIn(t, root, full, "integration-changed.sh")
	if status != 0 {
		t.Fatalf("exit %d, want 0\n%s", status, out)
	}
	ran, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return out, strings.TrimSuffix(string(ran), "\n")
}
