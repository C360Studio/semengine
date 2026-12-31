package graph

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/c360studio/semengine/internal/graphreply"
	"github.com/c360studio/semengine/pkg/errs"
)

type exactEntityRequesterFunc func(context.Context, string, []byte, time.Duration) ([]byte, error)

func (fn exactEntityRequesterFunc) RequestClassified(
	ctx context.Context,
	subject string,
	data []byte,
	timeout time.Duration,
) ([]byte, error) {
	return fn(ctx, subject, data, timeout)
}

func TestExactEntityReaderClassifiesInvalidIDBeforeTransport(t *testing.T) {
	called := false
	requester := exactEntityRequesterFunc(func(context.Context, string, []byte, time.Duration) ([]byte, error) {
		called = true
		return nil, nil
	})
	_, err := newTestExactEntityReader(t, requester).ReadExactEntity(context.Background(), "not-six-parts")
	if called {
		t.Fatal("invalid entity ID reached transport")
	}
	var classified *errs.ClassifiedError
	if !errors.As(err, &classified) || classified.Class != errs.ErrorInvalid || classified.Code != ErrorCodeInvalidRequest {
		t.Fatalf("error = %v, want invalid/invalid_request", err)
	}
}

// ReadExactEntity is an exported boundary that returns an error, so a nil context is
// refused there, before any request (developer contract, "Context ownership"). The
// requester here would answer a valid read, so only the boundary's own check can refuse.
func TestExactEntityReaderRefusesNilContextBeforeTransport(t *testing.T) {
	const entityID = "acme.ops.robotics.gcs.drone.001"
	var nilCtx context.Context
	called := false
	requester := exactEntityRequesterFunc(func(context.Context, string, []byte, time.Duration) ([]byte, error) {
		called = true
		return []byte(`{"entity":{"id":"` + entityID + `","triples":[]},"kv_revision":17}`), nil
	})
	exact, err := newTestExactEntityReader(t, requester).ReadExactEntity(nilCtx, entityID)
	if err == nil || called || exact != nil {
		t.Fatalf("ReadExactEntity(nil) = (%+v, %v), requester called = %v; want a refusal before any request",
			exact, err, called)
	}
}

func TestExactEntityReaderReturnsValidatedEntityAndRevision(t *testing.T) {
	const entityID = "acme.ops.robotics.gcs.drone.001"
	requester := exactEntityRequesterFunc(func(_ context.Context, subject string, data []byte, _ time.Duration) ([]byte, error) {
		if subject != "graph.ingest.query.entity" {
			t.Fatalf("subject = %q", subject)
		}
		var request struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(data, &request); err != nil || request.ID != entityID {
			t.Fatalf("request = %s, err = %v", data, err)
		}
		return []byte(`{"entity":{"id":"` + entityID + `","version":999,"triples":[]},"kv_revision":17}`), nil
	})

	reader := newTestExactEntityReader(t, requester)
	exact, err := reader.ReadExactEntity(context.Background(), entityID)
	if err != nil {
		t.Fatalf("ReadExactEntity: %v", err)
	}
	if exact.Entity == nil || exact.Entity.ID != entityID || exact.KVRevision != 17 {
		t.Fatalf("exact = %#v", exact)
	}
	// The reply's entity carries a stale "version" key, a field the type does not
	// define; the revision reported is the KV revision, and the key is ignored on decode.
}

func TestExactEntityReaderRejectsZeroRevisionAndMismatchedEntity(t *testing.T) {
	const entityID = "acme.ops.robotics.gcs.drone.001"
	tests := []string{
		`{"entity":{"id":"` + entityID + `","triples":[]},"kv_revision":0}`,
		`{"entity":{"id":"acme.ops.robotics.gcs.drone.002","triples":[]},"kv_revision":2}`,
	}
	for _, response := range tests {
		requester := exactEntityRequesterFunc(func(context.Context, string, []byte, time.Duration) ([]byte, error) {
			return []byte(response), nil
		})
		if exact, err := newTestExactEntityReader(t, requester).ReadExactEntity(context.Background(), entityID); err == nil {
			t.Fatalf("response %s returned %#v", response, exact)
		}
	}
}

func newTestExactEntityReader(t *testing.T, requester exactEntityRequesterFunc) *ExactEntityReader {
	t.Helper()
	reader, err := NewExactEntityReader(requester, time.Second)
	if err != nil {
		t.Fatalf("NewExactEntityReader: %v", err)
	}
	return reader
}

// A negative timeout would give every request a context that has already
// expired, so each read would fail while the caller's context is live. The
// constructor refuses it. Zero stays valid and reaches the requester as zero,
// whose own default applies.
func TestNewExactEntityReaderRefusesNegativeTimeoutAndPassesZeroThrough(t *testing.T) {
	const entityID = "acme.ops.robotics.gcs.drone.001"
	var timeouts []time.Duration
	requester := exactEntityRequesterFunc(func(_ context.Context, _ string, _ []byte, timeout time.Duration) ([]byte, error) {
		timeouts = append(timeouts, timeout)
		return []byte(`{"entity":{"id":"` + entityID + `","triples":[]},"kv_revision":17}`), nil
	})

	if reader, err := NewExactEntityReader(requester, -time.Nanosecond); err == nil || reader != nil {
		t.Fatalf("NewExactEntityReader(-1ns) = (%v, %v), want (nil, error)", reader, err)
	}

	reader, err := NewExactEntityReader(requester, 0)
	if err != nil {
		t.Fatalf("NewExactEntityReader(0): %v, want a reader: zero means the requester's default", err)
	}
	if _, err := reader.ReadExactEntity(context.Background(), entityID); err != nil {
		t.Fatalf("ReadExactEntity: %v", err)
	}
	if len(timeouts) != 1 || timeouts[0] != 0 {
		t.Fatalf("requester saw timeouts %v, want [0]: a zero timeout is passed through", timeouts)
	}
}

// graph-ingest sends one transient refusal with no code: that its start has not completed. The
// reader names it, so a caller can tell it from every other transient failure.
func TestExactEntityReaderNamesANotStartedRefusal(t *testing.T) {
	for _, tt := range []struct {
		name       string
		reply      error
		transient  bool
		notStarted bool
	}{
		{"transient, no code", errs.ClassifiedCode(errs.ErrorTransient, "", errors.New("refused")), true, true},
		{"transient, internal", errs.ClassifiedCode(errs.ErrorTransient, "internal", errors.New("refused")), true, false},
		{"invalid, no code", errs.ClassifiedCode(errs.ErrorInvalid, "", errors.New("refused")), false, false},
		{"no reply", context.DeadlineExceeded, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			requester := exactEntityRequesterFunc(func(context.Context, string, []byte, time.Duration) ([]byte, error) {
				return nil, tt.reply
			})
			_, err := newTestExactEntityReader(t, requester).ReadExactEntity(t.Context(), "acme.ops.robotics.gcs.drone.001")
			if !errors.Is(err, tt.reply) {
				t.Errorf("error %v does not reach the reply %v", err, tt.reply)
			}
			if got := errors.Is(err, errs.ErrNotStarted); got != tt.notStarted {
				t.Errorf("matches ErrNotStarted = %t, want %t: %v", got, tt.notStarted, err)
			}
			if got := errs.IsTransient(err); got != tt.transient {
				t.Errorf("IsTransient = %t, want %t: %v", got, tt.transient, err)
			}
		})
	}
}

// The error of a read graph-ingest replied to carries when, whatever the reply was. A read that got
// no reply, and the refusal before graph-ingest's start has completed, carry no time.
func TestExactEntityReaderErrorCarriesTheReply(t *testing.T) {
	const entityID = "acme.ops.robotics.gcs.drone.001"
	for _, tt := range []struct {
		name    string
		id      string
		body    string
		err     error
		replied bool
	}{
		{"not found", entityID, "", errs.ClassifiedCode(errs.ErrorInvalid, ErrorCodeEntityNotFound, errors.New("refused")), true},
		{"a refusal natsclient makes for the responder", entityID, "",
			errs.ClassifiedCode(errs.ErrorInvalid, "response_too_large", errors.New("refused")), true},
		{"a reply that is no JSON", entityID, "x", nil, true},
		{"a stored value the reader refuses", entityID,
			`{"entity":{"id":"acme.ops.robotics.gcs.drone.002","triples":[]},"kv_revision":2}`, nil, true},
		{"not started", entityID, "", errs.ClassifiedCode(errs.ErrorTransient, "", errors.New("refused")), false},
		{"no reply in time", entityID, "", context.DeadlineExceeded, false},
		{"an ID refused before sending", "not-six-parts", "", nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before := time.Now()
			_, err := newTestExactEntityReader(t, exactEntityRequesterFunc(
				func(context.Context, string, []byte, time.Duration) ([]byte, error) { return []byte(tt.body), tt.err },
			)).ReadExactEntity(t.Context(), tt.id)
			if err == nil {
				t.Fatal("the read succeeded")
			}
			at, replied := graphreply.At(err)
			if replied != tt.replied {
				t.Fatalf("carries a reply = %t, want %t: %v", replied, tt.replied, err)
			}
			if replied && (at.Before(before) || at.After(time.Now())) {
				t.Errorf("replied at %v, want a time within the call", at)
			}
		})
	}
}
