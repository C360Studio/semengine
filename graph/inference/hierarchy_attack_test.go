// Attack tests — permanent CI fixtures.

package inference

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAttack_AddToContainers_Concurrent: fifty births at once, of three entities
// and of three IDs that are containers. Every birth succeeds, and a container's
// birth adds it to no container, so the store ends holding the six IDs born and
// the one container no birth names (pressure's type container), and nothing else.
func TestAttack_AddToContainers_Concurrent(t *testing.T) {
	store := newFakeStore()

	hi := newTestInference(t, store)

	entities := []string{
		// Real entities
		"c360.semstreams-hierarchy-test.sensor.environmental.temperature.temp-001",
		"c360.semstreams-hierarchy-test.sensor.environmental.temperature.temp-002",
		"c360.semstreams-hierarchy-test.sensor.environmental.pressure.press-001",
		// Container entities (should be skipped)
		"c360.semstreams-hierarchy-test.sensor.environmental.temperature.group",
		"c360.semstreams-hierarchy-test.sensor.environmental.group.container",
		"c360.semstreams-hierarchy-test.sensor.group.container.level",
	}

	const goroutines = 50
	var wg sync.WaitGroup

	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			entityID := entities[idx%len(entities)]
			assert.NoError(t, addHierarchy(context.Background(), hi, store, entityID))
		}(g)
	}
	wg.Wait()

	// Seven: the three entities and their four containers, which are the type
	// containers of temperature and of pressure, and the taxonomy and source
	// containers all three share. If a container's birth added it to containers,
	// the store would hold more: the source container's birth alone would add two.
	//
	// The inference's own creates are not counted: a container's birth here puts
	// it in the store as another writer would, racing the inference's create, so
	// how many of the inference's creates commit (one to four) depends on the
	// schedule. What the store holds does not.
	assert.ElementsMatch(t, []string{
		"c360.semstreams-hierarchy-test.sensor.environmental.temperature.temp-001",
		"c360.semstreams-hierarchy-test.sensor.environmental.temperature.temp-002",
		"c360.semstreams-hierarchy-test.sensor.environmental.pressure.press-001",
		"c360.semstreams-hierarchy-test.sensor.environmental.temperature.group",
		"c360.semstreams-hierarchy-test.sensor.environmental.pressure.group",
		"c360.semstreams-hierarchy-test.sensor.environmental.group.container",
		"c360.semstreams-hierarchy-test.sensor.group.container.level",
	}, store.heldIDs(), "the entities born and their four containers, and nothing else")
}

// TestAttack_EdgeCaseInputs verifies handling of unusual input strings.
func TestAttack_EdgeCaseInputs(t *testing.T) {
	testCases := []struct {
		name     string
		entityID string
	}{
		{"empty string", ""},
		{"single character", "a"},
		{"single dot", "."},
		{"leading dot", ".a.b.c.d.e.f"},
		{"trailing dot", "a.b.c.d.e.f."},
		{"multiple trailing dots", "a.b.c.d.e.group..."},
		{"double dots", "a..b.c.d.e.group"},
		{"very long ID", strings.Repeat("a.", 1000) + "group"},
		{"unicode", "c360.semstreams-hierarchy-test.环境.sensor.温度.group"},
		{"special chars", "c360.semstreams-hierarchy-test.env$ironmental.sensor.temp@.group"},
		{"newline", "a.b.c.d.e\n.group"},
		{"null byte", "a.b.c.d.e\x00.group"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			hi := newTestInference(t, store)

			require.NotPanics(t, func() {
				_ = addHierarchy(context.Background(), hi, store, tc.entityID)
			}, "AddToContainers panicked on %q", tc.entityID)
		})
	}
}

// TestAttack_ConcurrentBirthsCreateEachContainerOnce: many births of one entity
// at once each ask storage for the entity's three containers, so several can
// find one absent and race to create it. The store's create is atomic and refuses
// every loser with natsclient.ErrKVKeyExists, which the inference takes as the
// container existing: every birth succeeds and each container is created once.
func TestAttack_ConcurrentBirthsCreateEachContainerOnce(t *testing.T) {
	store := newFakeStore()

	hi := newTestInference(t, store)

	// Create same entity from multiple goroutines
	const goroutines = 100
	var wg sync.WaitGroup

	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			assert.NoError(t, addHierarchy(context.Background(), hi, store, "c360.semstreams-hierarchy-test.sensor.environmental.temperature.temp-001"))
		}()
	}
	wg.Wait()

	// Each container was created once, by the create that won.
	createdEntities := store.getCreatedEntities()
	assert.Len(t, createdEntities, 3,
		"each of the three containers is created once despite concurrent births")
}

// TestAttack_ManyBirthsOfOneTypeCreateThreeContainers: ten thousand births of
// one type, one after another, each ask storage for the type's three containers
// through the create; the first creates them and every later birth's create is
// refused because they exist, so three creates commit. The inference keeps
// nothing per birth.
func TestAttack_ManyBirthsOfOneTypeCreateThreeContainers(t *testing.T) {
	store := newFakeStore()

	hi := newTestInference(t, store)

	// 10,000 births of one type: 130 instances, each born many times
	const entityCount = 10000
	for i := 0; i < entityCount; i++ {
		entityID := "c360.semstreams-hierarchy-test.sensor.environmental.temp.instance-" + string(rune('A'+i%26)) + string(rune('0'+i%10))
		require.NoError(t, addHierarchy(context.Background(), hi, store, entityID))
	}

	createdEntities := store.getCreatedEntities()
	assert.Len(t, createdEntities, 3, "one type's three containers, each created once")
	assert.Len(t, store.createCalls(), 3*entityCount, "every birth asked storage for each container")
}

// heldIDs returns the ID of every entity the store holds.
func (s *fakeStore) heldIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Collect(maps.Keys(s.entities))
}
