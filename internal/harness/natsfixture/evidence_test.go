package natsfixture

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// nats-fixture › "Evidence is partial, never absent", scenario "Server unreachable": the log is
// written and jetstream.json records the connection error.
func TestEvidenceWithAnUnreachableServer(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(t.TempDir(), "unreachable")
	if err := writeEvidence(folder, []byte("the log\n"), nil, readJetStream(t.Context(), "nats://token@"+addr)); err != nil {
		t.Fatalf("writeEvidence: %v", err)
	}
	log, err := os.ReadFile(filepath.Join(folder, "server.log"))
	if err != nil || string(log) != "the log\n" {
		t.Errorf("server.log = %q, %v; want the log as given", log, err)
	}
	raw, err := os.ReadFile(filepath.Join(folder, "jetstream.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Errors []string `json:"errors"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("jetstream.json does not decode: %v\n%s", err, raw)
	}
	if len(doc.Errors) != 1 || !strings.HasPrefix(doc.Errors[0], "connect: ") {
		t.Errorf("jetstream.json errors = %q, want one connect error", doc.Errors)
	}
	if strings.Contains(string(raw), "token") {
		t.Errorf("jetstream.json carries the broker password:\n%s", raw)
	}
}

// nats-fixture › "A failed test leaves its server's evidence", scenario "Two failures whose names give
// the same folder name": every failure's two files survive, the repeated run's included, also when the
// name fills a file name's 255 bytes, which leaves no room for a suffix, or is longer.
func TestEvidenceOfEarlierFailuresIsKept(t *testing.T) {
	root := t.TempDir()
	full := "TestRead/" + strings.Repeat("x", 246)
	failures := []struct{ name, content string }{
		{"TestRead/a/b", "nested"}, {"TestRead/a_b", "sibling"}, {"TestRead/a_b", "sibling again"},
		{full, "full"}, {full, "full again"}, {full + "x", "too long"},
	}
	folders := make([]string, len(failures))
	for i, f := range failures {
		folder, err := writeNewEvidence(root, f.name, []byte(f.content), nil, evidence{Errors: []string{f.content}})
		if err != nil {
			t.Fatalf("evidence of %s: %v", f.content, err)
		}
		folders[i] = folder
	}
	// The first keeps the plain name; each is one folder directly below the package's.
	if got := filepath.Base(folders[0]); got != "TestRead_a_b" {
		t.Errorf("the first failure's folder is %q, want TestRead_a_b", got)
	}
	if got := filepath.Base(folders[3]); got != strings.Replace(full, "/", "_", 1) {
		t.Errorf("the first folder of a 255-byte name is %q, want the whole name", got)
	}
	for i, f := range failures {
		if rel, err := filepath.Rel(root, folders[i]); err != nil || strings.Count(rel, string(filepath.Separator)) != 1 {
			t.Errorf("folder of %s is %q below the root (%v), want <package>/<test>", f.content, rel, err)
		}
		log, err := os.ReadFile(filepath.Join(folders[i], "server.log"))
		if err != nil || string(log) != f.content {
			t.Errorf("server.log of %s = %q, %v", f.content, log, err)
		}
		raw, err := os.ReadFile(filepath.Join(folders[i], "jetstream.json"))
		if err != nil {
			t.Errorf("jetstream.json of %s: %v", f.content, err)
			continue
		}
		var doc struct {
			Errors []string `json:"errors"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil || len(doc.Errors) != 1 || doc.Errors[0] != f.content {
			t.Errorf("jetstream.json of %s = %s (%v)", f.content, raw, err)
		}
	}
}

// A test that stops its own server gets a folder name that fits a file name's 255 bytes and still
// ends in the container ID, however long the test's name.
func TestOwnFolderFitsAFileName(t *testing.T) {
	got := filepath.Base(ownFolder("root", strings.Repeat("x", 300), "0123456789abcdef"))
	if len(got) > 255 || !strings.HasSuffix(got, "-own-0123456789ab") {
		t.Errorf("ownFolder = %q (%d bytes), want at most 255 ending in the container ID", got, len(got))
	}
}

// A test or package name becomes one folder below its parent, never a path that climbs out.
func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		"TestA/sub case":       "TestA_sub_case",
		"github.com/x/y pid 7": "github.com_x_y_pid_7",
		"..":                   "__",
		"":                     "_",
		"keep-these_chars.123": "keep-these_chars.123",
		"../../etc":            ".._.._etc",
	} {
		if got := safeName(in); got != want {
			t.Errorf("safeName(%q) = %q, want %q", in, got, want)
		}
	}
}
