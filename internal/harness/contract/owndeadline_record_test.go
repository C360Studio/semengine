package contract

// ownDeadlineRecord counts, per package directory, the deadline calls in its test files that were in the tree
// before TestNoOwnDeadlineInTests could see them: a context.WithTimeout or context.WithDeadline on the test's own
// context, or a polling call such as require.Eventually, with no `// Own deadline: <reason>` comment on the line
// above. A package's count may only fall. A change that removes or marks one of its calls lowers the count here in
// the same change, and a package at zero has no entry. A package not listed may add no such call.
var ownDeadlineRecord = map[string]int{
	"component":                    1,
	"config":                       25,
	"graph/embedding":              3,
	"graph/follower":               1,
	"graph/query":                  1,
	"graph/readiness":              3,
	"internal/cache":               1,
	"internal/harness/natsfixture": 11,
	"internal/harness/probe":       2,
	"internal/harness/prochost":    11,
	"internal/lifecycleguard":      2,
	"internal/maxdelivery":         2,
	"internal/smoke":               6,
	"message":                      1,
	"metric":                       1,
	"natsclient":                   67,
	"natsclient/storagereport":     6,
	"output/websocket":             4,
	"pkg/buffer":                   4,
	"pkg/graphview":                2,
	"pkg/lifecycle":                2,
	"pkg/lifecyclecleanup":         1,
	"processor/graph-clustering":   2,
	"processor/graph-embedding":    1,
	"processor/graph-index":        5,
	"processor/graph-ingest":       144,
	"processor/graph-query":        3,
	"processor/rule":               1,
	"service":                      39,
	"storage/objectstore":          8,
}
