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
