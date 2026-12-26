package inference

import (
	"encoding/json"
	"testing"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/payloadregistry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestContainerEntityRoundTrip: a container payload, registered by
// RegisterPayloads, survives the production decoder unchanged, and it exposes
// its ID and facts verbatim as the graph.Graphable graph-ingest reads.
func TestContainerEntityRoundTrip(t *testing.T) {
	reg := payloadregistry.New()
	require.NoError(t, RegisterPayloads(reg))

	const id = "c360.semstreams-hierarchy-test.sensor.environmental.temperature.group"
	sent := &ContainerEntity{
		ID:    id,
		Facts: []message.Triple{hierarchyTriple(id, "entity.type.class", "hierarchy.container", hierarchyTestTime)},
	}
	data, err := json.Marshal(message.NewBaseMessage(HierarchyContainerMessageType(), sent, "test"))
	require.NoError(t, err)

	decoded, err := message.NewDecoder(reg).Decode(data)
	require.NoError(t, err)

	got, ok := decoded.Payload().(*ContainerEntity)
	require.True(t, ok, "payload decoded as %T", decoded.Payload())
	require.NoError(t, got.Validate())
	assert.Equal(t, HierarchyContainerMessageType(), got.Schema())
	assert.Equal(t, id, got.EntityID())
	require.Len(t, got.Triples(), 1)
	fact := got.Triples()[0]
	assert.Equal(t, id, fact.Subject)
	assert.Equal(t, "entity.type.class", fact.Predicate)
	assert.Equal(t, "hierarchy.container", fact.Object)
	assert.True(t, fact.Timestamp.Equal(hierarchyTestTime))
}

// TestContainerEntityRefusesMalformedID: Validate refuses a carried ID that is
// not a six-part entity ID.
func TestContainerEntityRefusesMalformedID(t *testing.T) {
	assert.Error(t, (&ContainerEntity{ID: "a.b.c.d.group"}).Validate())
}
