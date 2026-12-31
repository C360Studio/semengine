package rule

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/graphmutation"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
)

// standInRequester answers the three requests the triple writer sends: the
// exact read, the conditional replace and the append. Each answer function is
// handed the 1-based number of that kind of request; an answer left nil fails
// the test when it is asked for.
type standInRequester struct {
	t         *testing.T
	read      func(n int) ([]byte, error)
	reconcile func(n int) ([]byte, error)
	append    func(n int) ([]byte, error)

	reads, reconciles, appends int
	reconciled                 []graph.ReconcilePredicatesRequest
	appended                   []graph.AppendTriplesRequest
}

func (s *standInRequester) RequestClassified(_ context.Context, subject string, data []byte, _ time.Duration) ([]byte, error) {
	s.t.Helper()
	switch subject {
	case entityReadSubject(s.t):
		s.reads++
		require.NotNil(s.t, s.read, "unexpected read")
		return s.read(s.reads)
	case mutationSubject(s.t, graphmutation.ReconcilePredicates):
		s.reconciles++
		var request graph.ReconcilePredicatesRequest
		require.NoError(s.t, json.Unmarshal(data, &request))
		s.reconciled = append(s.reconciled, request)
		require.NotNil(s.t, s.reconcile, "unexpected conditional replace")
		return s.reconcile(s.reconciles)
	case mutationSubject(s.t, graphmutation.AppendTriples):
		s.appends++
		var request graph.AppendTriplesRequest
		require.NoError(s.t, json.Unmarshal(data, &request))
		s.appended = append(s.appended, request)
		require.NotNil(s.t, s.append, "unexpected append")
		return s.append(s.appends)
	}
	s.t.Fatalf("unexpected subject %q", subject)
	return nil, nil
}

func (s *standInRequester) requests() int { return s.reads + s.reconciles + s.appends }

func entityReadSubject(t *testing.T) string {
	t.Helper()
	for _, verb := range graph.QueryVerbs() {
		if verb.Responder == graph.ResponderGraphIngest && verb.Name == "entity" {
			return verb.Subject
		}
	}
	t.Fatal("the verb table declares no entity read for graph-ingest")
	return ""
}

func mutationSubject(t *testing.T, operation graphmutation.Operation) string {
	t.Helper()
	subject, err := graphmutation.Subject(operation)
	require.NoError(t, err)
	return subject
}

func newStandInWriter(t *testing.T, requester *standInRequester) *tripleWriter {
	t.Helper()
	requester.t = t
	writer, err := newTripleWriter(requester)
	require.NoError(t, err)
	return writer
}

// entityReply is graph-ingest's exact-read reply: the entity holding the given
// statements, at revision.
func entityReply(t *testing.T, id string, revision uint64, statements ...message.Triple) []byte {
	t.Helper()
	for i := range statements {
		statements[i].Subject = id
		statements[i].Confidence = 1
		statements[i].Timestamp = time.Date(2026, 11, 28, 6, 0, 0, 0, time.UTC)
	}
	body, err := json.Marshal(graph.ExactEntity{
		Entity: &graph.EntityState{ID: id, Triples: statements}, KVRevision: revision,
	})
	require.NoError(t, err)
	return body
}

func appliedReply(t *testing.T, id string, revision uint64) []byte {
	t.Helper()
	body, err := json.Marshal(graph.EntityMutationResponse{
		Outcome: graph.MutationApplied, Entity: &graph.EntityState{ID: id}, KVRevision: revision,
	})
	require.NoError(t, err)
	return body
}

// revisionMismatch is the reply graph-ingest sends when the entity moved past
// the expected revision, as natsclient rebuilds it from the wire.
func revisionMismatch() error {
	return errs.ClassifiedCode(errs.ErrorInvalid, errs.CodeRevisionMismatch, errors.New("expected revision is stale"))
}

// commitUnknown is a request failure that is neither a classified reply nor a
// proof that nothing was delivered: a reply that never came.
func commitUnknown() error { return errors.New("nats: timeout") }

// tripleWrite is one of the writer's three writes, named for the action it serves.
type tripleWrite struct {
	name  string
	write func(w *tripleWriter, ctx context.Context, subject, predicate string) error
}

func tripleWrites() []tripleWrite {
	return []tripleWrite{
		{"add", func(w *tripleWriter, ctx context.Context, subject, predicate string) error {
			return w.add(ctx, "rule-1", subject, predicate, "on")
		}},
		{"remove", func(w *tripleWriter, ctx context.Context, subject, predicate string) error {
			return w.remove(ctx, "rule-1", subject, predicate)
		}},
		{"update", func(w *tripleWriter, ctx context.Context, subject, predicate string) error {
			return w.replace(ctx, "rule-1", subject, predicate, "on")
		}},
	}
}

func TestTripleWriterRefusesBeforeSending(t *testing.T) {
	declareTestPredicates()
	id := droneID(t)

	cases := []struct {
		name, subject, predicate string
	}{
		{"a five-part subject", "c360.platform1.robotics.mav1.drone", declaredPredicate},
		{"a seven-part subject", id + ".extra", declaredPredicate},
		{"an empty subject", "", declaredPredicate},
		{"an undeclared predicate", id, undeclaredPredicate},
		{"a two-part predicate", id, "test.alert"},
	}
	for _, write := range tripleWrites() {
		for _, tc := range cases {
			t.Run(write.name+"/"+tc.name, func(t *testing.T) {
				requester := &standInRequester{}
				err := write.write(newStandInWriter(t, requester), t.Context(), tc.subject, tc.predicate)
				require.Error(t, err)
				assert.True(t, errs.IsInvalid(err), "classified invalid: %v", err)
				assert.Zero(t, requester.requests(), "nothing is sent")
			})
		}
	}

	// A remove over a predicate only another source holds reads, then sends no
	// replace: the read is what shows there is nothing of the rules' to clear.
	t.Run("remove/only another source's statements", func(t *testing.T) {
		requester := &standInRequester{read: func(int) ([]byte, error) {
			return entityReply(t, id, 4,
				message.Triple{Predicate: declaredPredicate, Object: "x", Source: "sensor-feed"},
				message.Triple{Predicate: declaredPredicate, Object: "y", Source: "operator"},
			), nil
		}}
		err := newStandInWriter(t, requester).remove(t.Context(), "rule-1", id, declaredPredicate)
		require.Error(t, err)
		assert.True(t, errs.IsInvalid(err), "classified invalid: %v", err)
		assert.ErrorContains(t, err, declaredPredicate)
		assert.ErrorContains(t, err, "sensor-feed")
		assert.ErrorContains(t, err, "operator")
		assert.Equal(t, 1, requester.reads)
		assert.Zero(t, requester.reconciles, "no replace is sent")
	})
}

func TestTripleWriterRetries(t *testing.T) {
	declareTestPredicates()
	id := droneID(t)
	held := message.Triple{Predicate: declaredPredicate, Object: "old", Source: "rule_engine"}
	// Each read answers a revision one higher than the last, so a replace
	// that re-read carries the revision of the read just before it.
	readAtRising := func(n int) ([]byte, error) { return entityReply(t, id, uint64(10+n), held), nil }

	replaces := []tripleWrite{tripleWrites()[1], tripleWrites()[2]}
	for _, write := range replaces {
		t.Run(write.name+"/a mismatch, then success", func(t *testing.T) {
			requester := &standInRequester{read: readAtRising, reconcile: func(n int) ([]byte, error) {
				if n == 1 {
					return nil, revisionMismatch()
				}
				return appliedReply(t, id, 13), nil
			}}
			require.NoError(t, write.write(newStandInWriter(t, requester), t.Context(), id, declaredPredicate))
			assert.Equal(t, 2, requester.reads)
			require.Equal(t, 2, requester.reconciles)
			assert.Equal(t, uint64(11), requester.reconciled[0].ExpectedRevision)
			assert.Equal(t, uint64(12), requester.reconciled[1].ExpectedRevision, "the retry is bound to the second read")
			for _, sent := range requester.reconciled {
				assert.Equal(t, id, sent.EntityID)
				assert.Equal(t, "rule_engine", sent.Source)
				assert.Equal(t, []string{declaredPredicate}, sent.Predicates)
			}
		})

		t.Run(write.name+"/mismatches every time", func(t *testing.T) {
			requester := &standInRequester{read: readAtRising, reconcile: func(int) ([]byte, error) {
				return nil, revisionMismatch()
			}}
			err := write.write(newStandInWriter(t, requester), t.Context(), id, declaredPredicate)
			require.Error(t, err)
			assert.True(t, errors.Is(err, errs.ErrRevisionMismatch), "the last mismatch returns: %v", err)
			assert.Equal(t, 5, requester.reconciles, "exactly five replaces")
			assert.Equal(t, 5, requester.reads)
		})

		t.Run(write.name+"/commit unknown", func(t *testing.T) {
			requester := &standInRequester{read: readAtRising, reconcile: func(int) ([]byte, error) {
				return nil, commitUnknown()
			}}
			err := write.write(newStandInWriter(t, requester), t.Context(), id, declaredPredicate)
			var transport *graphmutation.TransportError
			require.True(t, errors.As(err, &transport), "a transport failure: %v", err)
			assert.Equal(t, graphmutation.TransportCommitUnknown, transport.Outcome)
			assert.Equal(t, 1, requester.reconciles, "never retried")
		})
	}

	// Scenario "An outage between mismatches": four mismatches, then the fifth
	// attempt's read or replace finds no responder. A sixth answered replace
	// would succeed, and is not sent.
	for _, write := range replaces {
		for _, refused := range []string{"read", "replace"} {
			t.Run(write.name+"/four mismatches, a refused "+refused+", a fifth mismatch", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					answered := 0
					requester := &standInRequester{
						read: func(n int) ([]byte, error) {
							if refused == "read" && n == 5 {
								return nil, nats.ErrNoResponders
							}
							return readAtRising(n)
						},
						reconcile: func(n int) ([]byte, error) {
							if refused == "replace" && n == 5 {
								return nil, nats.ErrNoResponders
							}
							if answered++; answered <= 5 {
								return nil, revisionMismatch()
							}
							return appliedReply(t, id, 99), nil
						},
					}
					writer := newStandInWriter(t, requester)
					writer.retry = &graphRetry{packID: testPackID, limit: time.Minute}
					err := write.write(writer, t.Context(), id, declaredPredicate)
					require.ErrorIs(t, err, errs.ErrRevisionMismatch, "the last mismatch returns")
					assert.Equal(t, 5, answered, "exactly five answered replaces")
					assert.Equal(t, 6, requester.reads, "the refused attempt reads again")
				})
			})
		}
	}

	t.Run("add/sends the same append until it is taken", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			requester := &standInRequester{append: func(n int) ([]byte, error) {
				if n < 3 {
					return nil, nats.ErrNoResponders
				}
				return json.Marshal(graph.AppendTriplesResponse{Results: []graph.AppendSubjectResult{{
					EntityID: id, Outcome: graph.MutationApplied, KVRevision: 12,
				}}})
			}}
			writer := newStandInWriter(t, requester)
			writer.retry = &graphRetry{packID: testPackID, limit: time.Minute}
			require.NoError(t, writer.add(t.Context(), "rule-1", id, declaredPredicate, "on"))
			require.Len(t, requester.appended, 3)
			assert.Equal(t, requester.appended[0], requester.appended[2])
		})
	})

	t.Run("remove/desires nothing", func(t *testing.T) {
		requester := &standInRequester{read: readAtRising, reconcile: func(int) ([]byte, error) {
			return appliedReply(t, id, 12), nil
		}}
		require.NoError(t, newStandInWriter(t, requester).remove(t.Context(), "rule-1", id, declaredPredicate))
		require.Len(t, requester.reconciled, 1)
		assert.Empty(t, requester.reconciled[0].Desired)
	})

	t.Run("update/desires the one rule statement", func(t *testing.T) {
		requester := &standInRequester{read: readAtRising, reconcile: func(int) ([]byte, error) {
			return appliedReply(t, id, 12), nil
		}}
		before := time.Now()
		require.NoError(t, newStandInWriter(t, requester).replace(t.Context(), "rule-1", id, declaredPredicate, "new"))
		require.Len(t, requester.reconciled, 1)
		require.Len(t, requester.reconciled[0].Desired, 1)
		assertRuleStatement(t, requester.reconciled[0].Desired[0], id, "new", before)
	})

	// An add commits nothing it can safely send twice: an append that met a
	// failure may already have landed, so whatever it meets it is sent once.
	appendAnswers := map[string]func(n int) ([]byte, error){
		"a revision mismatch": func(int) ([]byte, error) { return nil, revisionMismatch() },
		"commit unknown":      func(int) ([]byte, error) { return nil, commitUnknown() },
		"a transient failed subject": func(int) ([]byte, error) {
			return json.Marshal(graph.AppendTriplesResponse{Results: []graph.AppendSubjectResult{{
				EntityID: id, Outcome: graph.MutationFailed,
				Error: &graph.MutationFailure{Class: errs.ErrorTransient.String(), Code: graph.ErrorCodeInternal},
			}}})
		},
		"success": func(int) ([]byte, error) {
			return json.Marshal(graph.AppendTriplesResponse{Results: []graph.AppendSubjectResult{{
				EntityID: id, Outcome: graph.MutationApplied, KVRevision: 3,
			}}})
		},
	}
	for name, answer := range appendAnswers {
		t.Run("add/sent once on "+name, func(t *testing.T) {
			requester := &standInRequester{append: answer}
			before := time.Now()
			err := newStandInWriter(t, requester).add(t.Context(), "rule-1", id, declaredPredicate, 7)
			if name == "success" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
			require.Equal(t, 1, requester.appends)
			assert.Zero(t, requester.reads+requester.reconciles)
			require.Len(t, requester.appended[0].Triples, 1)
			// JSON decodes the number back as float64.
			assertRuleStatement(t, requester.appended[0].Triples[0], id, float64(7), before)
		})
	}
}

// assertRuleStatement checks the metadata the writer stamps on every statement:
// the rule source, written out from the rule-actions spec, confidence 1 and a
// write time no earlier than before.
func assertRuleStatement(t *testing.T, got message.Triple, subject string, object any, before time.Time) {
	t.Helper()
	assert.Equal(t, subject, got.Subject)
	assert.Equal(t, declaredPredicate, got.Predicate)
	assert.Equal(t, object, got.Object)
	assert.Equal(t, "rule_engine", got.Source)
	assert.Equal(t, 1.0, got.Confidence)
	assert.False(t, got.Timestamp.Before(before), "timestamp %s is the write time", got.Timestamp)
}

// Requirement: rule-processor/"The wait for a graph request is limited for each
// outage", scenario "A later outage", for the writer's operations that read
// before they write: the read's reply counts, whatever comes after it.
func TestTripleWriterSeesEachReply(t *testing.T) {
	declareTestPredicates()
	id := droneID(t)
	const limit = 15 * time.Second
	read := func(source string) func(int) ([]byte, error) {
		return func(int) ([]byte, error) {
			return entityReply(t, id, 4, message.Triple{Predicate: declaredPredicate, Object: "old", Source: source}), nil
		}
	}
	appended := func(n int) ([]byte, error) {
		if n == 1 {
			return nil, nats.ErrNoResponders
		}
		return json.Marshal(graph.AppendTriplesResponse{Results: []graph.AppendSubjectResult{{
			EntityID: id, Outcome: graph.MutationApplied, KVRevision: 12,
		}}})
	}
	pastLimit := func(t *testing.T, requester *standInRequester) *tripleWriter {
		writer := newStandInWriter(t, requester)
		writer.retry = &graphRetry{packID: testPackID, limit: limit}
		writer.retry.giveUp()
		return writer
	}

	t.Run("a refusal made here after an answered read", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			requester := &standInRequester{read: read("sensor-feed"), append: appended}
			writer := pastLimit(t, requester)
			require.ErrorContains(t, writer.remove(t.Context(), "rule-1", id, declaredPredicate), "holds no rule statement")
			require.NoError(t, writer.add(t.Context(), "rule-1", id, declaredPredicate, "on"), "the next outage is waited for")
			assert.Equal(t, 2, requester.appends)
		})
	})

	t.Run("a refusal made here before anything is sent", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			requester := &standInRequester{append: appended}
			writer := pastLimit(t, requester)
			require.Error(t, writer.remove(t.Context(), "rule-1", id, "not.declared.here"))
			require.ErrorIs(t, writer.add(t.Context(), "rule-1", id, declaredPredicate, "on"), nats.ErrNoResponders)
			assert.Equal(t, 1, requester.appends)
		})
	})

	t.Run("a write not taken after an answered read", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			requester := &standInRequester{read: read("rule_engine"), reconcile: func(n int) ([]byte, error) {
				if n == 1 {
					return nil, nats.ErrNoResponders
				}
				return appliedReply(t, id, 12), nil
			}}
			require.NoError(t, pastLimit(t, requester).replace(t.Context(), "rule-1", id, declaredPredicate, "on"))
			assert.Equal(t, 2, requester.reconciles)
		})
	})

	// Reads are answered and writes never: that is one outage, or it would
	// never end.
	t.Run("a write never taken, each read answered", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			began := time.Now()
			requester := &standInRequester{read: read("rule_engine"), reconcile: func(int) ([]byte, error) {
				if time.Since(began) > 10*limit {
					return appliedReply(t, id, 12), nil
				}
				return nil, nats.ErrNoResponders
			}}
			err := pastLimit(t, requester).replace(t.Context(), "rule-1", id, declaredPredicate, "on")
			require.ErrorIs(t, err, nats.ErrNoResponders)
			assert.Equal(t, limit, time.Since(began))
		})
	})

	// graph-ingest comes back within the limit, answers one read and goes away
	// again: the reply ended the first outage, so the second has its own limit.
	t.Run("a second outage during the wait", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			began := time.Now()
			back := limit - time.Second
			requester := &standInRequester{
				read: func(n int) ([]byte, error) {
					if time.Since(began) < back {
						return nil, nats.ErrNoResponders
					}
					return read("rule_engine")(n)
				},
				reconcile: func(int) ([]byte, error) {
					if time.Since(began) < back+10*time.Second {
						return nil, nats.ErrNoResponders
					}
					return appliedReply(t, id, 12), nil
				},
			}
			writer := newStandInWriter(t, requester)
			writer.retry = &graphRetry{packID: testPackID, limit: limit}
			require.NoError(t, writer.replace(t.Context(), "rule-1", id, declaredPredicate, "on"))
		})
	})
}
