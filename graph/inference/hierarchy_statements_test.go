package inference

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAddToContainersStopsAtFirstFailure: AddToContainers returns the first
// failed container birth and no statements with it, so graph-ingest can refuse
// the birth, and creates no container after the failed one: a birth that will
// be refused writes nothing more. Containers are created type, taxonomy, source;
// each is failed in turn, so the containers before it are created and none
// after it.
func TestAddToContainersStopsAtFirstFailure(t *testing.T) {
	const entityID = "c360.semstreams-hierarchy-test.sensor.environmental.temperature.temp-001"
	injected := errors.New("injected failure")

	containers := []struct {
		level string
		id    string
	}{
		{"type", "c360.semstreams-hierarchy-test.sensor.environmental.temperature.group"},
		{"taxonomy", "c360.semstreams-hierarchy-test.sensor.environmental.group.container"},
		{"source", "c360.semstreams-hierarchy-test.sensor.group.container.level"},
	}

	for i, failed := range containers {
		t.Run(failed.level+" container birth", func(t *testing.T) {
			store := newFakeStore()
			store.createErr = injected
			store.failOn = failed.id
			hi := newTestInference(t, store)

			triples, err := hi.AddToContainers(context.Background(), entityID, hierarchyTestTime)

			require.Error(t, err, "a failed container birth must fail the call")
			assert.ErrorIs(t, err, injected)
			assert.Empty(t, triples, "no statements are returned beside an error")

			// The fake records only the creates it did not refuse.
			var before []string
			for _, c := range containers[:i] {
				before = append(before, c.id)
			}
			assert.Equal(t, before, nilIfEmpty(store.createCalls()),
				"the containers before the failed one are created, and none after it")
		})
	}
}

// nilIfEmpty lets an empty slice compare equal to a nil one.
func nilIfEmpty(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	return s
}

// TestAddToContainersStampsSourceAndTime: every statement the inference derives
// (the membership edges it returns and each new container's type statement)
// names graph-ingest's hierarchy producer as its source and carries the
// triggering time it was given, never the clock.
func TestAddToContainersStampsSourceAndTime(t *testing.T) {
	const entityID = "c360.semstreams-hierarchy-test.sensor.environmental.temperature.temp-001"
	at := time.Date(2025, 3, 4, 5, 6, 7, 8, time.UTC)

	store := newFakeStore()
	hi := newTestInference(t, store)

	returned, err := hi.AddToContainers(context.Background(), entityID, at)
	require.NoError(t, err)

	// Three membership edges are returned; three containers are born with one
	// statement each.
	require.Len(t, returned, 3)
	created := store.getCreatedEntities()
	require.Len(t, created, 3)

	check := func(kind string, triples []message.Triple) {
		t.Helper()
		for _, triple := range triples {
			assert.Equal(t, graph.SourceHierarchy, triple.Source,
				"%s %s %s: source", kind, triple.Subject, triple.Predicate)
			assert.True(t, triple.Timestamp.Equal(at),
				"%s %s %s: timestamp %v, want %v", kind, triple.Subject, triple.Predicate, triple.Timestamp, at)
		}
	}
	check("returned", returned)
	for _, container := range created {
		require.Len(t, container.Triples, 1)
		check("container", container.Triples)
	}
}

// TestAddToContainersRefusesZeroTime: an inference given no
// triggering time has nothing to stamp its statements with, so it refuses
// before it births a container.
func TestAddToContainersRefusesZeroTime(t *testing.T) {
	store := newFakeStore()
	hi := newTestInference(t, store)

	triples, err := hi.AddToContainers(context.Background(),
		"c360.semstreams-hierarchy-test.sensor.environmental.temperature.temp-001", time.Time{})

	require.Error(t, err)
	assert.ErrorIs(t, err, errHierarchyTimeUnset)
	assert.Empty(t, triples)
	assert.Empty(t, store.createCalls())
}
