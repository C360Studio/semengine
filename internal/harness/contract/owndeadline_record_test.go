package contract

// ownDeadlineRecord counts, per package directory, the deadline calls in its test files that were in the tree
// before TestNoOwnDeadlineInTests could see them: a context.WithTimeout or context.WithDeadline on the test's own
// context, or a polling call such as require.Eventually, with no `// Own deadline: <reason>` comment on the line
// above. A package's count may only fall. A change that removes or marks one of its calls lowers the count here in
// the same change, and a package at zero has no entry. A package not listed may add no such call.
var ownDeadlineRecord = map[string]int{
	"processor/graph-ingest": 133,
}
