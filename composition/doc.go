// Package composition validates a component composition — the boot
// configuration's components composed with the catalog a binary registers —
// as a pure function, and projects it as a graph.
//
// Two evidence classes share one interpreter (ADR-100):
//
//   - Validate(catalog, cfg) is the offline judgment: each factory's static
//     port declarer (component.Registration.Ports) predicts the ports the next
//     boot would admit, with no NATS, no process, and no construction. Two
//     components whose exclusive claims clash are judged by
//     component.Declaration.ConflictWith, the rule boot admission applies.
//   - Analyze(declarations, streams) is the graph-level half of the same
//     function over declarations and the configuration's explicit streams.
//     It refuses any stream, explicit or derived from a JetStream output,
//     whose subject filter could capture a graph request subject
//     (reserved_subject_capture), and reports every NATS, NATS-request or
//     JetStream port subject, in either lane, and every explicit stream
//     subject that fails the subject grammar (malformed_subject). It refuses
//     a NATS-request input overlapping a subject of graph.QueryVerbs() that is
//     not its factory's to answer, or that an earlier instance of the responder
//     already declares (request_subject_conflict); it sees declared ports only.
//   - AnalyzeConfigured(declarations, streams, components) is Analyze plus the
//     one finding that needs a setting: it warns when a graph-query enable key
//     is true and no component of the factory that answers it is in the
//     composition (missing_responder). Validate reports its result, and
//     service's component manager runs it over what was admitted at boot and
//     refuses to boot on an error-severity finding (ADR-100 decision 3).
//
// FlowPaths and Mermaid read the projected graph: Mermaid draws it, and
// FlowPaths answers, for each input node, every node reachable from it. The
// component manager's flowgraph and paths routes serve them.
//
// Findings carry a closed vocabulary (the Type* constants), one severity table
// (severityOf), non-nil arrays, and a deterministic order, so two runs over
// equal inputs marshal to byte-equal JSON. A product checks a composition in
// its own tests by calling Validate and requiring an empty Errors list.
package composition
