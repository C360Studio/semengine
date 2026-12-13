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
	Account *jetstream.AccountInfo `json:"account,omitempty"`
	Streams []evidenceStream       `json:"streams"`
	Errors  []string               `json:"errors,omitempty"`
}

// keepEvidence writes the fixture's server evidence to <EvidenceEnv>/<package>/<name> when
// EvidenceEnv is set and the fixture holds a container. A write failure goes to logf: the test has
// already failed, and the evidence only helps explain why.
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
	folder := filepath.Join(dir, safeName(testPackage()), safeName(name))
	if err := writeEvidence(ctx, folder, url, log, logErr); err != nil {
		logf("natsfixture: keep server evidence in %s: %v", folder, err)
		return
	}
	logf("natsfixture: server evidence kept in %s", folder)
}

// writeEvidence writes server.log (log, with logErr appended when the read failed) and
// jetstream.json (the account, stream and consumer information read from the broker at url) into
// folder. server.log is written whatever the broker does.
func writeEvidence(ctx context.Context, folder, url string, log []byte, logErr error) error {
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
	b, err := json.MarshalIndent(readJetStream(ctx, url), "", "  ")
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	if err := os.WriteFile(filepath.Join(folder, "jetstream.json"), append(b, '\n'), 0o644); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// readJetStream reads the account, every stream and every stream's consumers from the broker at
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
	if info, err := js.AccountInfo(ctx); err != nil {
		ev.Errors = append(ev.Errors, "account info: "+err.Error())
	} else {
		ev.Account = info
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
