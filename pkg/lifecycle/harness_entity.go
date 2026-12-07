package lifecycle

import (
	"encoding/json"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/payloadregistry"
	semtypes "github.com/c360studio/semengine/pkg/types"
	"github.com/c360studio/semengine/vocabulary"
)

// HarnessMessageType returns the message.Type stamped on every entity the
// harness Manager births — key "lifecycle.harness.v1". Registered by
// RegisterPayloads, which a consumer or test calls on its payload registry,
// with floor control (ADR-103), so a harness birth passes graph-ingest's
// registered-type gate and a harness entity can arrive on the fact lane as
// itself.
func HarnessMessageType() message.Type {
	return message.Type{
		Domain:   "lifecycle",
		Category: "harness",
		Version:  "v1",
	}
}

// HarnessEntity is the verbatim Graphable carrier for a harness-born entity.
// The harness's triples come from the registered workflow schema
// (Manager.Register), so the carrier holds them as facts rather than deriving
// them: EntityID() is the field and Triples() returns the facts unchanged.
// Lifecycle entities reach graph-ingest only on the mutation lane: Manager
// stamps HarnessMessageType on the create it sends, and graph-ingest refuses
// that create unless the type is registered (RegisterPayloads). The stream
// lane refuses lifecycle's reserved source, so a harness entity published on
// a Graphable input is not stored.
type HarnessEntity struct {
	ID    string           `json:"id"`
	Facts []message.Triple `json:"facts"`
}

// EntityID implements graph.Graphable.
func (e *HarnessEntity) EntityID() string { return e.ID }

// Triples implements graph.Graphable: the facts, verbatim.
func (e *HarnessEntity) Triples() []message.Triple { return e.Facts }

// Schema implements message.Payload.
func (e *HarnessEntity) Schema() message.Type { return HarnessMessageType() }

// Validate implements message.Payload: the carried ID must be a well-formed
// entity ID.
func (e *HarnessEntity) Validate() error { return semtypes.ValidateEntityID(e.ID) }

// MarshalJSON implements json.Marshaler with the alias idiom.
func (e *HarnessEntity) MarshalJSON() ([]byte, error) {
	type alias HarnessEntity
	return json.Marshal((*alias)(e))
}

// UnmarshalJSON implements json.Unmarshaler with the alias idiom.
func (e *HarnessEntity) UnmarshalJSON(data []byte) error {
	type alias HarnessEntity
	return json.Unmarshal(data, (*alias)(e))
}

// RegisterPayloads registers lifecycle.harness.v1 with the supplied registry.
// A consumer that births lifecycle participants calls it on the registry it
// gives graph-ingest, at process bootstrap, and a test on the registry it
// builds.
func RegisterPayloads(reg *payloadregistry.Registry) error {
	return reg.Register(&payloadregistry.Registration{
		Domain:          "lifecycle",
		Category:        "harness",
		Version:         "v1",
		Description:     "Lifecycle harness participant entity (verbatim carrier)",
		Factory:         func() any { return &HarnessEntity{} },
		IndexingProfile: vocabulary.IndexingProfileControl,
	})
}
