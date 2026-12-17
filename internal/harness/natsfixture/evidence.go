package natsfixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/testcontainers/testcontainers-go"
)

// The evidence a failed test leaves (#962). When a CI Integration job fails, the job log was all
// that remained: the NATS server each package ran against went with the runner, so a failure that
// depended on what the server held (which consumer stayed, whether a recreated stream kept old
// messages) could not be explained. With EvidenceEnv set, a failed test writes its server's log and
// JetStream state under that folder before the server is emptied or removed, and CI uploads the
// folder. A go test -timeout panic runs no cleanup, so the servers it leaves running are collected
// afterwards by CollectLeftovers.
const (
	// EvidenceEnv names the folder evidence is written under; unset, nothing is written.
	EvidenceEnv = "SEMENGINE_NATS_EVIDENCE_DIR"
	// evidenceBudget bounds reading one server's log and JetStream state. The failed test's own
	// context has already ended when its cleanups run.
	evidenceBudget = 30 * time.Second
	// nameLimit is how much of a test's name a folder keeps before a suffix, so that both fit the
	// 255 bytes a file name may have.
	nameLimit = 200
)

// evidenceStream is one stream as the server reports it, with its consumers.
type evidenceStream struct {
	Info      *jetstream.StreamInfo     `json:"info"`
	Consumers []*jetstream.ConsumerInfo `json:"consumers"`
	Errors    []string                  `json:"errors,omitempty"`
}

// evidence is the content of jetstream.json. A read that failed is recorded in Errors beside what
// was read, so the file is partial rather than absent.
type evidence struct {
	Streams []evidenceStream `json:"streams"`
	Errors  []string         `json:"errors,omitempty"`
}

// keepEvidence writes the fixture's server evidence, read from its container, to a new folder for
// name (writeNewEvidence) when EvidenceEnv is set and the fixture holds a container. A write
// failure goes to logf: the test has already failed, and the evidence only helps explain why.
func (f *Fixture) keepEvidence(name string, logf func(format string, args ...any)) {
	dir := os.Getenv(EvidenceEnv)
	if dir == "" {
		return
	}
	f.mu.Lock()
	c, url := f.container, f.url
	f.mu.Unlock()
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), evidenceBudget)
	defer cancel()
	log, logErr := containerLogs(ctx, c)
	folder, err := writeNewEvidence(dir, name, log, logErr, readJetStream(ctx, url))
	if err != nil {
		logf("natsfixture: keep server evidence in %s: %v", folder, err)
		return
	}
	logf("natsfixture: server evidence kept in %s", folder)
}

// writeNewEvidence writes the evidence to <dir>/<package>/<name> and returns that folder. When that
// folder cannot be made it writes to <name>-<random number> instead, the name cut to nameLimit: the
// folder is already there (two test names can give one safeName, and go test -count repeats a
// name), so an earlier failure's files stay, or the name is too long for the filesystem.
func writeNewEvidence(dir, name string, log []byte, logErr error, ev evidence) (string, error) {
	parent := filepath.Join(dir, safeName(testPackage()))
	folder := filepath.Join(parent, safeName(name))
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return folder, err
	}
	if os.Mkdir(folder, 0o755) != nil {
		var err error
		if folder, err = os.MkdirTemp(parent, fmt.Sprintf("%.*s-*", nameLimit, safeName(name))); err != nil {
			return folder, err
		}
	}
	return folder, writeEvidence(folder, log, logErr, ev)
}

// ownFolder is where an own server's evidence goes: one folder per test and container, so two
// fixtures never share one, the test's name cut to nameLimit.
func ownFolder(dir, testName, id string) string {
	return filepath.Join(dir, safeName(testPackage()), safeName(fmt.Sprintf("%.*s-own-%s", nameLimit, testName, shortID(id))))
}

// writeProvisional writes the container's log and JetStream state, read under ctx bounded by
// evidenceBudget, to the fixture's own folder before an explicit Stop removes the container. The
// files are on disk before the removal, so a go test -timeout panic later in the test, which runs
// no cleanup, still leaves them for the upload; New's cleanup removes them if the test passes. A
// paused or unreachable broker costs at most the connect's dial timeout and is recorded as a read
// error. Only a write that succeeded is recorded, so a retried Stop tries again and a passing
// test's cleanup removes nothing it did not write; a write failure goes to the fixture's log.
func (f *Fixture) writeProvisional(ctx context.Context, c testcontainers.Container, folder, url string) {
	ctx, cancel := context.WithTimeout(ctx, evidenceBudget)
	defer cancel()
	log, logErr := containerLogs(ctx, c)
	err := writeEvidence(folder, log, logErr, readJetStream(ctx, url))
	f.mu.Lock()
	if err == nil {
		f.provisional = folder
	}
	logf := f.logf
	f.mu.Unlock()
	if err != nil && logf != nil {
		logf("natsfixture: keep server evidence in %s: %v", folder, err)
	}
}

// writeEvidence writes server.log (log, with logErr appended when the read failed) and
// jetstream.json (ev) into folder.
func writeEvidence(folder string, log []byte, logErr error, ev evidence) error {
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	if logErr != nil {
		log = fmt.Appendf(log, "\nnatsfixture: read container log: %v\n", logErr)
	}
	var errs []error
	if err := os.WriteFile(filepath.Join(folder, "server.log"), log, 0o644); err != nil {
		errs = append(errs, err)
	}
	b, err := json.MarshalIndent(ev, "", "  ")
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	if err := os.WriteFile(filepath.Join(folder, "jetstream.json"), append(b, '\n'), 0o644); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// readJetStream reads every stream and every stream's consumers from the broker at
// url, recording each failed read and carrying on with the rest.
func readJetStream(ctx context.Context, url string) evidence {
	ev := evidence{Streams: []evidenceStream{}}
	if url == "" {
		ev.Errors = append(ev.Errors, "no client URL: the server did not finish starting")
		return ev
	}
	nc, err := connect(ctx, url)
	if err != nil {
		ev.Errors = append(ev.Errors, "connect: "+err.Error())
		return ev
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		ev.Errors = append(ev.Errors, "jetstream: "+err.Error())
		return ev
	}
	streams := js.ListStreams(ctx)
	for info := range streams.Info() {
		s := evidenceStream{Info: info, Consumers: []*jetstream.ConsumerInfo{}}
		stream, err := js.Stream(ctx, info.Config.Name)
		if err != nil {
			s.Errors = append(s.Errors, "look up stream: "+err.Error())
			ev.Streams = append(ev.Streams, s)
			continue
		}
		consumers := stream.ListConsumers(ctx)
		for ci := range consumers.Info() {
			s.Consumers = append(s.Consumers, ci)
		}
		if err := consumers.Err(); err != nil {
			s.Errors = append(s.Errors, "list consumers: "+err.Error())
		}
		ev.Streams = append(ev.Streams, s)
	}
	if err := streams.Err(); err != nil {
		ev.Errors = append(ev.Errors, "list streams: "+err.Error())
	}
	return ev
}

// safeName makes s one path element below its parent: every byte outside [A-Za-z0-9._-] becomes
// '_', and a name of only dots becomes underscores, so it cannot climb out of the folder.
func safeName(s string) string {
	if strings.Trim(s, ".") == "" {
		return strings.Repeat("_", max(len(s), 1))
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			return r
		}
		return '_'
	}, s)
}
