package graph

// AppliedSequenceRequest is the appliedSequence verb's request: has graph-ingest applied the
// input a caller published for EntityID to Stream at stream sequence Sequence, or a newer input
// of that entity on that stream? All three come from the caller's own publish: the entity the
// input names and the stream and sequence its publish acknowledgement reports. Sequence is
// at least 1. The entity's field is entity_id, not EntityRequest's id, so it reads apart from the
// stream and sequence beside it.
type AppliedSequenceRequest struct {
	EntityID string `json:"entity_id"`
	Stream   string `json:"stream"`
	Sequence uint64 `json:"sequence"`
}

// AppliedSequenceResponse is the reply of the appliedSequence verb. Reached is true only when
// graph-ingest has applied the entity's inputs on the named stream up to Sequence or later, in
// the generation the server reports for that stream when the request is answered: a stream
// deleted and created again is a new generation. Every other case is false, nothing recorded for
// the entity included, so false means "not known applied", never "absent". The answer speaks
// only for the entity's inputs on that one stream; a caller publishing to several streams asks
// for each.
type AppliedSequenceResponse struct {
	Reached bool `json:"reached"`
}
