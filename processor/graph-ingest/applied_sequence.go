package graphingest

// appliedSequenceReached is the appliedSequence verb's answer for an entity's stored record on
// one stream. It is true only when the record exists, holds generation, the stream's current
// one, and holds seq or a later sequence. One entity's inputs are applied in order on one lane
// and the record moves only after the entity write commits, so a record at or past seq means
// every earlier input of that entity on that stream was applied first, or will take the late
// path, which never creates an absent entity. Any other case is false: nothing recorded is not
// evidence of anything, and a record from another generation speaks for a stream that is gone.
// Generations are compared for equality, never order, as the redelivery guard compares them.
func appliedSequenceReached(record guardRecord, found bool, generation, seq uint64) bool {
	return found && record.generation == generation && record.seq >= seq
}
