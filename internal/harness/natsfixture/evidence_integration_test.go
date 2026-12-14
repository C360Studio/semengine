//go:build integration

package natsfixture

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// evidencePackage is this package's import path as a folder name, spelled from the requirement
// (one folder per package, every byte outside [A-Za-z0-9._-] made '_'), not read from the fixture.
const evidencePackage = "github.com_c360studio_semengine_internal_harness_natsfixture"

// failedTB reports its test failed without failing it, so the cleanups that keep a failed test's
// evidence run while the real test still passes or fails on its own assertions.
type failedTB struct{ testing.TB }

func (failedTB) Failed() bool { return true }

// makeStreamAndConsumer creates the stream EVIDENCE and the durable consumer watcher on js.
func makeStreamAndConsumer(t *testing.T, js jetstream.JetStream) {
	t.Helper()
	if _, err := CreateStream(t.Context(), js, jetstream.FileStorage, "EVIDENCE", "evidence.>"); err != nil {
		t.Fatal(err)
	}
	if _, err := js.CreateOrUpdateConsumer(t.Context(), "EVIDENCE", jetstream.ConsumerConfig{Durable: "watcher"}); err != nil {
		t.Fatal(err)
	}
}

// requireEvidence checks folder holds server.log with the server's ready line and jetstream.json
// naming the stream EVIDENCE and its consumer watcher. It decodes the JSON generically, by the
// field names the server's own API uses, rather than through the writer's types.
func requireEvidence(t *testing.T, folder string) {
	t.Helper()
	log, err := os.ReadFile(filepath.Join(folder, "server.log"))
	if err != nil {
		t.Fatalf("server.log: %v; folder holds %v", err, listDir(t, filepath.Dir(folder)))
	}
	if !bytes.Contains(log, []byte(readyLog)) {
		t.Errorf("server.log has no %q line:\n%s", readyLog, log)
	}
	raw, err := os.ReadFile(filepath.Join(folder, "jetstream.json"))
	if err != nil {
		t.Fatalf("jetstream.json: %v", err)
	}
	var doc struct {
		Streams []struct {
			Info struct {
				Config struct {
					Name string `json:"name"`
				} `json:"config"`
			} `json:"info"`
			Consumers []struct {
				Name string `json:"name"`
			} `json:"consumers"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("jetstream.json does not decode: %v\n%s", err, raw)
	}
	for _, s := range doc.Streams {
		if s.Info.Config.Name == "EVIDENCE" {
			if !slices.ContainsFunc(s.Consumers, func(c struct {
				Name string `json:"name"`
			}) bool {
				return c.Name == "watcher"
			}) {
				t.Errorf("stream EVIDENCE has no consumer watcher in jetstream.json:\n%s", raw)
			}
			return
		}
	}
	t.Errorf("jetstream.json names no stream EVIDENCE:\n%s", raw)
}

// listDir names what dir holds, for a failure message.
func listDir(t *testing.T, dir string) []string {
	t.Helper()
	var names []string
	_ = filepath.WalkDir(dir, func(p string, _ os.DirEntry, _ error) error {
		names = append(names, p)
		return nil
	})
	return names
}

// files names the regular files under dir: evidence is files, and an emptied folder holds none.
func files(t *testing.T, dir string) []string {
	t.Helper()
	var names []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, _ error) error {
		if d != nil && d.Type().IsRegular() {
			names = append(names, p)
		}
		return nil
	})
	return names
}

// openConn opens a connection to url that the test's cleanup closes before the reset's own
// end-of-test check.
func openConn(t testing.TB, url string) *nats.Conn {
	return Open(t, url, func(_ context.Context, u string) (*nats.Conn, func(context.Context) error, error) {
		nc, err := nats.Connect(u, nats.MaxReconnects(0))
		if err != nil {
			return nil, nil, err
		}
		return nc, func(context.Context) error { nc.Close(); return nil }, nil
	})
}

// failRecorder records what the fixture reports instead of failing the test, runs the cleanups it
// was given when asked, and reports Failed once anything was recorded: a test the fixture itself
// fails, watched from outside.
type failRecorder struct{ *recordingTB }

func (r failRecorder) Failed() bool { return len(r.fatals)+len(r.errors) > 0 }

func newFailRecorder(t *testing.T) failRecorder {
	return failRecorder{&recordingTB{TB: t, ctx: t.Context()}}
}

// sharedServer is a shared server that t's cleanup stops.
func sharedServer(t *testing.T) *Shared {
	s := &Shared{}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), stopBound)
		defer cancel()
		if err := s.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	return s
}

// recorded reports whether any recorded message contains want.
func recorded(msgs []string, want string) bool {
	return slices.ContainsFunc(msgs, func(m string) bool { return strings.Contains(m, want) })
}

// nats-fixture › "A failed test leaves its server's evidence", scenario "A test failed by the
// connection check". Every assertion of the test passes; only the end-of-test connection check
// fails it, so the evidence must be kept after that check.
func TestLeakCheckFailureKeepsSharedServerEvidence(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EvidenceEnv, dir)
	s := sharedServer(t)
	rec := newFailRecorder(t)
	url := s.Reset(rec)
	if rec.Failed() {
		t.Fatalf("Reset failed: fatals %q, errors %q", rec.fatals, rec.errors)
	}
	nc, err := nats.Connect(url, nats.MaxReconnects(0))
	if err != nil {
		t.Fatal(err)
	}
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	makeStreamAndConsumer(t, js)
	rec.runCleanups() // the test ends with nc still open
	nc.Close()
	if !recorded(rec.errors, "still open after the test ended") {
		t.Fatalf("the connection check did not fail the test: errors %q", rec.errors)
	}
	requireEvidence(t, filepath.Join(dir, evidencePackage, "TestLeakCheckFailureKeepsSharedServerEvidence"))
}

// nats-fixture › "A failed test leaves its server's evidence", scenario "A reset that fails with
// the server running".
func TestResetFailureKeepsSharedServerEvidence(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EvidenceEnv, dir)
	s := sharedServer(t)
	var url string
	t.Run("start", func(t *testing.T) { url = s.Reset(t) })
	// A connection no test closed, as an earlier test can leave one, fails the next reset.
	nc, err := nats.Connect(url, nats.MaxReconnects(0))
	if err != nil {
		t.Fatal(err)
	}
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	makeStreamAndConsumer(t, js)
	rec := newFailRecorder(t)
	s.Reset(rec)
	rec.runCleanups()
	nc.Close()
	if !recorded(rec.fatals, "a connection from an earlier test is still open") {
		t.Fatalf("the reset did not fail on the open connection: fatals %q", rec.fatals)
	}
	requireEvidence(t, filepath.Join(dir, evidencePackage, "TestResetFailureKeepsSharedServerEvidence"))
}

// nats-fixture › "A failed test leaves its server's evidence", scenario "A failed test with its
// own server".
func TestFailedTestKeepsOwnServerEvidence(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EvidenceEnv, dir)
	var id string
	t.Run("failed", func(t *testing.T) {
		// Own server: tests that an own server's cleanup keeps its evidence before Stop.
		f := New(failedTB{t})
		if err := f.Start(t.Context()); err != nil {
			t.Fatalf("Start: %v", err)
		}
		id = f.containerID
		makeStreamAndConsumer(t, f.JetStream())
	})
	requireEvidence(t, filepath.Join(dir, evidencePackage, "TestFailedTestKeepsOwnServerEvidence_failed-own-"+id[:12]))
	if containerExists(t, id) {
		t.Errorf("container %s still exists after the test; Stop should follow the evidence", id)
	}
}

// nats-fixture › "A failed test leaves its server's evidence", scenarios "A test fails before
// stopping its own server" and "A test stops its own server and then fails". The test removes its
// server itself, as a test of an outage does, so the container is gone before the cleanup learns
// the test failed; only the files Stop wrote before removing it can supply the evidence. They are
// checked before any cleanup runs, as the upload sees them after a go test -timeout panic, and
// again after the failed test's cleanup.
func TestExplicitStopKeepsOwnServerEvidence(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EvidenceEnv, dir)
	for _, order := range []string{"failure before Stop", "failure after Stop"} {
		t.Run(order, func(t *testing.T) {
			rec := newFailRecorder(t)
			// Own server: tests that a test stopping its own server still leaves evidence.
			f := New(rec)
			if err := f.Start(t.Context()); err != nil {
				t.Fatalf("Start: %v", err)
			}
			id := f.containerID
			makeStreamAndConsumer(t, f.JetStream())
			if order == "failure before Stop" {
				rec.Errorf("the test's assertion fails")
			}
			if err := stop(t, f); err != nil {
				t.Fatalf("Stop: %v", err)
			}
			if containerExists(t, id) {
				t.Fatalf("container %s still exists after Stop", id)
			}
			folder := filepath.Join(dir, evidencePackage, safeTestName(t.Name())+"-own-"+id[:12])
			requireEvidence(t, folder) // no cleanup has run: a timeout panic here leaves this
			if order == "failure after Stop" {
				rec.Errorf("the test's assertion fails")
			}
			rec.runCleanups()
			requireEvidence(t, folder)
		})
	}
}

// nats-fixture › "An explicit Stop writes the evidence before removal": a Stop that wrote the
// evidence and then failed to remove the server (Docker stopped it, but the remove request failed:
// a Stop deadline or a dropped Docker connection between the two) keeps the container and its ID
// for a retry. Neither a retried Stop nor the failed test's cleanup may replace those files with
// a read of the stopped server. The test builds that state from Stop's own first step and a Docker
// stop, because no real removal failure can be made to happen on demand.
func TestPartialStopKeepsTheFirstEvidence(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EvidenceEnv, dir)
	for _, next := range []string{"cleanup", "retried Stop"} {
		t.Run(next, func(t *testing.T) {
			rec := newFailRecorder(t)
			// Own server: tests that a partly failed Stop keeps the evidence it wrote.
			f := New(rec)
			if err := f.Start(t.Context()); err != nil {
				t.Fatalf("Start: %v", err)
			}
			id := f.containerID
			makeStreamAndConsumer(t, f.JetStream())
			folder := filepath.Join(dir, evidencePackage, safeTestName(t.Name())+"-own-"+id[:12])

			f.writeProvisional(t.Context(), f.container, ownFolder(dir, rec.Name(), id), f.url)
			if err := f.container.Stop(t.Context(), nil); err != nil {
				t.Fatalf("docker stop: %v", err)
			}
			requireEvidence(t, folder)
			rec.Errorf("the test's Stop failed")

			if next == "retried Stop" {
				if err := stop(t, f); err != nil {
					t.Fatalf("retried Stop: %v", err)
				}
			}
			rec.runCleanups()
			if containerExists(t, id) {
				t.Errorf("container %s still exists after the cleanup", id)
			}
			requireEvidence(t, folder)
		})
	}
}

// nats-fixture › "Evidence is partial, never absent": a Stop whose write fails records no
// folder, so the passing test's cleanup removes nothing it did not write.
func TestFailedEvidenceWriteRecordsNoFolder(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EvidenceEnv, dir)
	rec := newFailRecorder(t)
	// Own server: tests a Stop whose evidence write fails.
	f := New(rec)
	if err := f.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	// A file where the evidence folder goes makes the write fail.
	blocker := filepath.Join(dir, evidencePackage, safeTestName(t.Name())+"-own-"+f.containerID[:12])
	if err := os.MkdirAll(filepath.Dir(blocker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocker, []byte("not ours"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := stop(t, f); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	rec.runCleanups()
	if rec.Failed() {
		t.Fatalf("the fixture reported %q %q", rec.fatals, rec.errors)
	}
	if got, err := os.ReadFile(blocker); err != nil || string(got) != "not ours" {
		t.Errorf("the cleanup removed or changed a file it did not write: %q, %v", got, err)
	}
}

// nats-fixture › "A passing test's provisional evidence is discarded", scenario "A passing test that
// stops its own server": Stop writes the files before removing the server, and the passing test's cleanup
// removes them.
func TestExplicitStopWithoutFailureLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(EvidenceEnv, dir)
	rec := newFailRecorder(t)
	// Own server: tests that a passing test stopping its own server writes no evidence.
	f := New(rec)
	if err := f.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	id := f.containerID
	makeStreamAndConsumer(t, f.JetStream())
	if err := stop(t, f); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	requireEvidence(t, filepath.Join(dir, evidencePackage, safeTestName(t.Name())+"-own-"+id[:12]))
	rec.runCleanups()
	if rec.Failed() {
		t.Fatalf("the fixture reported %q %q", rec.fatals, rec.errors)
	}
	if got := files(t, dir); len(got) != 0 {
		t.Errorf("a passing test that stopped its own server left evidence: %v", got)
	}
}

// safeTestName spells a subtest name as a folder, from the requirement: '/' and ' ' become '_'.
func safeTestName(name string) string {
	return strings.NewReplacer("/", "_", " ", "_").Replace(name)
}

// nats-fixture › "Evidence is retained only for a failure", scenarios "A passing test" and "The
// variable unset".
func TestNoEvidenceWithoutFailureOrVariable(t *testing.T) {
	var s Shared
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), stopBound)
		defer cancel()
		if err := s.Stop(ctx); err != nil {
			t.Error(err)
		}
	})

	dir := t.TempDir()
	t.Setenv(EvidenceEnv, dir)
	t.Run("passed", func(t *testing.T) {
		js, err := jetstream.New(openConn(t, s.Reset(t)))
		if err != nil {
			t.Fatal(err)
		}
		makeStreamAndConsumer(t, js)
	})
	if got := listDir(t, dir); len(got) != 1 {
		t.Errorf("a passing test wrote evidence: %v", got)
	}

	// Unset, a relative folder would land in the working directory; it stays empty.
	t.Setenv(EvidenceEnv, "")
	work := t.TempDir()
	t.Chdir(work)
	t.Run("failed without the variable", func(t *testing.T) {
		tb := failedTB{t}
		js, err := jetstream.New(openConn(tb, s.Reset(tb)))
		if err != nil {
			t.Fatal(err)
		}
		makeStreamAndConsumer(t, js)
	})
	if got := listDir(t, work); len(got) != 1 {
		t.Errorf("a failed test with the variable unset wrote evidence: %v", got)
	}
}

// nats-fixture › "Evidence from servers a dead test process left", scenario "A server left
// running". The container is this test's own, standing in for one a killed process left: the
// collector reads only Docker and the broker, never the fixture.
func TestCollectLeftoversReadsARunningServer(t *testing.T) {
	f := startFixture(t)
	makeStreamAndConsumer(t, f.JetStream())
	dir := t.TempDir()
	var out bytes.Buffer
	if err := collectLeftovers(t.Context(), dir, processLabel(), &out); err != nil {
		t.Fatalf("collectLeftovers: %v\n%s", err, out.String())
	}
	folder := fmt.Sprintf("%s_pid_%d-%s", evidencePackage, os.Getpid(), f.containerID[:12])
	requireEvidence(t, filepath.Join(dir, "leftover", folder))
	if !containerExists(t, f.containerID) {
		t.Error("the collector removed the container")
	}
}

// nats-fixture › "The collector removes nothing", scenario "Nothing to collect".
func TestCollectLeftoversWithNothingToCollect(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if err := collectLeftovers(t.Context(), dir, testLabel+"=no such process", &out); err != nil {
		t.Fatalf("collectLeftovers with no container: %v", err)
	}
	if got := listDir(t, dir); len(got) != 1 {
		t.Errorf("collectLeftovers with no container wrote %v", got)
	}
}
