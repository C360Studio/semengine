package composition

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/flowgraph"
	"github.com/c360studio/semengine/internal/graphmutation"
)

// Analyze is the graph-level half of composition validation: it connects the
// declarations, analyzes connectivity, stream requirements, and interface
// contracts, and projects the graph. Validate runs it over declared
// components and service's component manager over the admitted ones, both
// through AnalyzeConfigured, which adds the findings that need a setting.
//
// streams is the configuration's explicit `streams` block (nil when it has
// none). Stream provisioning derives streams from JetStream OUTPUT ports and
// from this block; a JetStream subscriber whose subjects an explicit stream
// covers is fed even when its publishers use core NATS, so it is not a
// stream_requirement finding.
func Analyze(declarations []component.Declaration, streams config.StreamConfigs) *Result {
	result := newResult()
	sorted := append([]component.Declaration(nil), declarations...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].InstanceName < sorted[j].InstanceName })
	// The reserved-subject check reads only streams and port facts, so it runs
	// before the early returns: an explicit stream is refused even when no
	// component is enabled or the graph cannot be built.
	for _, finding := range reservedCaptureFindings(sorted, streams) {
		result.add(finding)
	}
	// The subject grammar check also reads only streams and port facts, and
	// runs before the early returns for the same reason.
	for _, finding := range malformedSubjectFindings(sorted, streams) {
		result.add(finding)
	}
	// So does the second-responder check.
	for _, finding := range requestConflictFindings(sorted) {
		result.add(finding)
	}

	if len(sorted) == 0 {
		result.add(Finding{
			Type: TypeEmptyComposition, Severity: severityOf(TypeEmptyComposition, nil),
			Component: "(none)",
			Message:   "composition declares no enabled components",
			Suggestions: []string{
				"Add at least one enabled component to the configuration",
				"A services-only process boots; this is a warning, not a refusal",
			},
		})
		result.finalize()
		return result
	}

	graph, err := flowgraph.BuildFromDeclarations(sorted)
	if err != nil {
		result.add(Finding{
			Type: TypeConnectionPatternError, Severity: severityOf(TypeConnectionPatternError, nil),
			Component: "(composition)",
			Message:   err.Error(),
			Suggestions: []string{
				"Let exactly one component write each KV bucket",
				"Declare graph-mutation ports with the canonical required nats-request shape",
			},
		})
		result.Graph = graphOf(sorted, nil)
		result.finalize()
		return result
	}

	analysis := graph.AnalyzeConnectivity()
	external := externalInputs(sorted)
	for _, node := range analysis.DisconnectedNodes {
		result.add(Finding{
			Type: TypeDisconnectedNode, Severity: severityOf(TypeDisconnectedNode, nil),
			Component:   node.ComponentName,
			Message:     node.Issue,
			Suggestions: append([]string{}, node.Suggestions...),
		})
	}
	for _, port := range analysis.OrphanedPorts {
		port := port
		if port.Issue == flowgraph.IssueNoPublishers && external[portKey{port.ComponentName, port.PortName}] {
			// The operator declared this input fed from outside the composition
			// (PortDefinition.External): no in-graph publisher is expected, so
			// the no-publisher orphan is not a finding. Every other finding on
			// the port — stream requirement, interface contracts — is unaffected.
			continue
		}
		result.add(orphanedPortFinding(port))
	}
	streamNames := subscriberStreamNames(sorted)
	for _, warning := range graph.ValidateStreamRequirements() {
		if explicitStreamCovers(streams, streamNames[portKey{warning.SubscriberComp, warning.SubscriberPort}], warning.Subjects) {
			continue // the subscriber's named stream is declared and captures its subjects; it is fed
		}
		publishers := append([]string(nil), warning.PublisherComps...)
		sort.Strings(publishers)
		result.add(Finding{
			Type: TypeStreamRequirement, Severity: severityOf(TypeStreamRequirement, nil),
			Component: warning.SubscriberComp,
			Port:      warning.SubscriberPort,
			Message: fmt.Sprintf(
				"JetStream subscriber expects a stream for subjects %v but its publishers [%s] use core NATS (no stream will be created)",
				warning.Subjects, strings.Join(publishers, ", ")),
			Suggestions: []string{
				"Publish through a jetstream output port on: " + strings.Join(publishers, ", "),
				"Or subscribe through a nats input port if durability is not required",
			},
		})
	}
	for _, finding := range interfaceFindings(sorted, graph) {
		result.add(finding)
	}
	result.Graph = graphOf(sorted, graph)
	result.finalize()
	return result
}

// AnalyzeConfigured is Analyze plus the findings that need a component's
// settings, which declarations do not carry: a missing_responder warning for
// each graph-query enable key that is true while no declaration is of the
// factory that answers what the key turns on. Validate and service's component
// manager call it, so boot and the offline check agree.
//
// components is the configuration's component map and supplies settings only:
// a component that is disabled or was refused is in it but has no declaration,
// and does not count as present. A graph-query declaration whose entry is
// absent from components, or does not decode, draws no warning; neither
// happens to a declaration made from that entry, which graph-query's own
// decoder has accepted.
func AnalyzeConfigured(
	declarations []component.Declaration, streams config.StreamConfigs, components config.ComponentConfigs,
) *Result {
	result := Analyze(declarations, streams)
	for _, finding := range missingResponderFindings(declarations, components) {
		result.add(finding)
	}
	result.finalize()
	return result
}

// graphQueryEnables holds graph-query's enable keys, read as its Config reads
// them: a key left out or null is false. The package cannot import graph-query,
// whose tests import this one.
type graphQueryEnables struct {
	Embedding bool `json:"embedding_enabled"`
	Spatial   bool `json:"spatial_enabled"`
	Temporal  bool `json:"temporal_enabled"`
}

// missingResponderFindings reports, for each graph-query declaration, each
// enable key its configuration sets true whose responder no declaration is an
// instance of. It matches factory names, not ports, because a responder need
// not declare the requests it answers.
func missingResponderFindings(declarations []component.Declaration, components config.ComponentConfigs) []Finding {
	present := map[string]bool{}
	for _, declaration := range declarations {
		present[declaration.FactoryIdentity] = true
	}
	var findings []Finding
	for _, declaration := range declarations {
		if declaration.FactoryIdentity != graph.ResponderGraphQuery {
			continue
		}
		var enables graphQueryEnables
		if err := json.Unmarshal(components[declaration.InstanceName].Config, &enables); err != nil {
			continue // an absent or empty configuration sets no key; AnalyzeConfigured says what else lands here
		}
		for _, need := range []struct {
			key       string
			enabled   bool
			responder string
		}{
			{"embedding_enabled", enables.Embedding, graph.ResponderGraphEmbedding},
			{"spatial_enabled", enables.Spatial, graph.ResponderGraphIndexSpatial},
			{"temporal_enabled", enables.Temporal, graph.ResponderGraphIndexTemporal},
		} {
			if !need.enabled || present[need.responder] {
				continue
			}
			findings = append(findings, Finding{
				Type: TypeMissingResponder, Severity: severityOf(TypeMissingResponder, nil),
				Component: declaration.InstanceName,
				Message: fmt.Sprintf("instance %q of factory %q sets %q to true, but this composition has no instance of "+
					"factory %q, which answers the requests that key turns on",
					declaration.InstanceName, declaration.FactoryIdentity, need.key, need.responder),
				Suggestions: []string{
					fmt.Sprintf("Enable a component of factory %q", need.responder),
					fmt.Sprintf("Or remove %q or set it to false, so those requests are refused as not enabled", need.key),
					"Or change nothing when that component runs in another process",
				},
			})
		}
	}
	return findings
}

// reservedSubjects returns the request subjects no stream may capture: the
// subjects of graph's query verbs in table order, then the graph mutation
// family. Both are read from their declarations, never spelled here.
func reservedSubjects() []string {
	var reserved []string
	for _, verb := range graph.QueryVerbs() {
		reserved = append(reserved, verb.Subject)
	}
	return append(reserved, graphmutation.SubjectFamily)
}

// reservedCaptureFindings reports each stream subject filter that overlaps a
// reserved request subject: a stream on such a filter would store the
// requests, which belong to their responders alone. The streams checked are
// the ones provisioning creates from the composition: the explicit block,
// named by key, and each JetStream output, named as provisioning names it (its
// stream name, else config.DeriveStreamName of its first subject). One finding
// per filter names the first reserved subject it captures.
func reservedCaptureFindings(declarations []component.Declaration, streams config.StreamConfigs) []Finding {
	reserved := reservedSubjects()
	var findings []Finding
	check := func(owner, port, stream string, filters []string) {
		for _, filter := range filters {
			for _, subject := range reserved {
				if !flowgraph.SubjectsOverlap(filter, subject) {
					continue
				}
				findings = append(findings, Finding{
					Type: TypeReservedSubjectCapture, Severity: severityOf(TypeReservedSubjectCapture, nil),
					Component: owner,
					Port:      port,
					Message: fmt.Sprintf("stream %q subject filter %q captures reserved request subject %q",
						stream, filter, subject),
					Suggestions: []string{
						"Narrow the stream's subjects so they share no subject with a graph request subject",
						"Graph request subjects belong to their responders; no stream may store them",
					},
				})
				break
			}
		}
	}
	for name, stream := range streams {
		check("config", "", name, stream.Subjects)
	}
	for _, declaration := range declarations {
		for index, port := range declaration.OutputPorts {
			if index >= len(declaration.OutputFacts) {
				continue
			}
			stream, ok := declaration.OutputFacts[index].Stream()
			if !ok {
				continue
			}
			subjects := stream.Subjects()
			name := stream.Name()
			if name == "" && len(subjects) > 0 {
				name = config.DeriveStreamName(subjects[0])
			}
			check(declaration.InstanceName, port.Name, name, subjects)
		}
	}
	return findings
}

// malformedSubjectFindings reports each subject that fails the subject
// grammar: every subject of every NATS, NATS-request and JetStream
// port, in both lanes, and of every explicit stream. A stream derived from a
// JetStream output holds that port's subjects, so it is not checked again.
// One finding per subject names where it is declared: the lane, port and
// field for a port, the stream key and field for an explicit stream.
func malformedSubjectFindings(declarations []component.Declaration, streams config.StreamConfigs) []Finding {
	var findings []Finding
	check := func(owner, port, where, field, subject string) {
		if flowgraph.ValidSubject(subject) {
			return
		}
		findings = append(findings, Finding{
			Type: TypeMalformedSubject, Severity: severityOf(TypeMalformedSubject, nil),
			Component: owner,
			Port:      port,
			Message:   fmt.Sprintf("%s field %q: subject %q is not a valid subject", where, field, subject),
			Suggestions: []string{
				"Write the subject as '.'-separated tokens, none empty, with no space, tab, line feed, carriage return or form feed",
				"Use '*' and '>' only as whole tokens, '>' only last; a token such as 'a*' is refused here although NATS reads it as a literal",
			},
		})
	}
	for _, name := range slices.Sorted(maps.Keys(streams)) {
		for index, subject := range streams[name].Subjects {
			check("config", "", fmt.Sprintf("stream %q", name), fmt.Sprintf("subjects[%d]", index), subject)
		}
	}
	checkLane := func(declaration component.Declaration, lane string, ports []component.Port, facts []component.PortFacts) {
		for index, port := range ports {
			if index >= len(facts) {
				continue
			}
			where := fmt.Sprintf("%s port %q", lane, port.Name)
			switch facts[index].Kind() {
			case component.PortKindNATS, component.PortKindNATSRequest:
				for _, subject := range facts[index].NATSSubjects() {
					check(declaration.InstanceName, port.Name, where, "subject", subject)
				}
			case component.PortKindJetStream:
				for i, subject := range facts[index].NATSSubjects() {
					check(declaration.InstanceName, port.Name, where, fmt.Sprintf("subjects[%d]", i), subject)
				}
			}
		}
	}
	for _, declaration := range declarations {
		checkLane(declaration, "input", declaration.InputPorts, declaration.InputFacts)
		checkLane(declaration, "output", declaration.OutputPorts, declaration.OutputFacts)
	}
	return findings
}

// requestConflictFindings reports a second responder on a declared verb:
// a NATS-request input overlapping a subject of graph.QueryVerbs() when its
// factory is not that verb's responder, or when an instance of the responder
// earlier in declarations, which arrive in instance-name order, already declares
// the verb. One finding per port names the first such subject in table order and
// the other party. It reads declared ports only: a component that subscribes
// without declaring a port is not seen.
func requestConflictFindings(declarations []component.Declaration) []Finding {
	verbs := graph.QueryVerbs()
	firstResponder := map[string]string{} // verb subject to the first responder instance declaring it
	var findings []Finding
	for _, declaration := range declarations {
		for index, port := range declaration.InputPorts {
			if index >= len(declaration.InputFacts) || declaration.InputFacts[index].Kind() != component.PortKindNATSRequest {
				continue
			}
			for _, subject := range declaration.InputFacts[index].NATSSubjects() {
				finding, conflict := requestConflict(declaration, port.Name, subject, verbs, firstResponder)
				if conflict {
					findings = append(findings, finding)
				}
			}
		}
	}
	return findings
}

// requestConflict judges one port subject against every verb it overlaps,
// recording the verbs its instance is the first responder to declare. It visits
// them all, past a first conflict, so a later instance is judged against every
// verb this one declares.
func requestConflict(
	declaration component.Declaration, portName, subject string, verbs []graph.QueryVerb, firstResponder map[string]string,
) (Finding, bool) {
	var finding Finding
	found := false
	for _, verb := range verbs {
		if !flowgraph.SubjectsOverlap(subject, verb.Subject) {
			continue
		}
		var party string
		first, claimed := firstResponder[verb.Subject]
		switch {
		case declaration.FactoryIdentity != verb.Responder:
			party = fmt.Sprintf("which factory %q answers", verb.Responder)
		case claimed && first != declaration.InstanceName:
			party = fmt.Sprintf("which instance %q of factory %q already answers", first, verb.Responder)
		default:
			firstResponder[verb.Subject] = declaration.InstanceName
			continue
		}
		if found {
			continue
		}
		found = true
		finding = Finding{
			Type: TypeRequestSubjectConflict, Severity: severityOf(TypeRequestSubjectConflict, nil),
			Component: declaration.InstanceName,
			Port:      portName,
			Message: fmt.Sprintf("instance %q of factory %q declares NATS-request input subject %q, overlapping %q, %s",
				declaration.InstanceName, declaration.FactoryIdentity, subject, verb.Subject, party),
			Suggestions: []string{
				"Serve this component's own verbs on a subject that overlaps no subject of graph.QueryVerbs()",
				"Run one instance of each graph query responder",
			},
		}
	}
	return finding, found
}

// explicitStreamCovers reports whether the subscriber is fed by an explicit
// stream declaration: a JetStream consumer binds to its declared stream BY
// NAME, and provisioning creates only explicit and JetStream-output-derived
// streams, so the explicit block must declare exactly that name AND one of
// its subjects must COVER (not merely overlap) each subscriber subject. An
// empty subject list is not covered: nothing a stream could feed.
func explicitStreamCovers(streams config.StreamConfigs, streamName string, subjects []string) bool {
	if len(subjects) == 0 || streamName == "" {
		return false
	}
	stream, declared := streams[streamName]
	if !declared {
		return false
	}
	for _, subject := range subjects {
		covered := false
		for _, filter := range stream.Subjects {
			if flowgraph.SubjectCovers(filter, subject) {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}

type portKey struct{ instance, port string }

// subscriberStreamNames indexes every JetStream input by the stream name it
// binds to (StreamFacts.Name, required on inputs by the port grammar).
func subscriberStreamNames(declarations []component.Declaration) map[portKey]string {
	names := map[portKey]string{}
	for _, declaration := range declarations {
		for index, port := range declaration.InputPorts {
			if index >= len(declaration.InputFacts) {
				continue
			}
			if stream, ok := declaration.InputFacts[index].Stream(); ok {
				names[portKey{declaration.InstanceName, port.Name}] = stream.Name()
			}
		}
	}
	return names
}

// externalInputs indexes the inputs declared fed from outside the composition.
func externalInputs(declarations []component.Declaration) map[portKey]bool {
	external := map[portKey]bool{}
	for _, declaration := range declarations {
		for _, port := range declaration.InputPorts {
			if port.External {
				external[portKey{declaration.InstanceName, port.Name}] = true
			}
		}
	}
	return external
}

func orphanedPortFinding(port flowgraph.OrphanedPort) Finding {
	severity := severityOf(TypeOrphanedPort, &port)
	var suggestions []string
	switch port.Issue {
	case flowgraph.IssueNoPublishers:
		if severity == SeverityError {
			suggestions = []string{
				"Connect an output from another component",
				"Check that source component is configured correctly",
				"If this input is fed from outside the composition, declare \"external\": true on the port " +
					"(a named override replaces the whole port, so restate it there)",
			}
		} else {
			suggestions = []string{"This port is optional and can remain unconnected"}
		}
	case flowgraph.IssueNoSubscribers:
		if port.Required && port.Pattern == component.PatternStream {
			suggestions = []string{
				"Consider connecting to a processor or output component",
				fmt.Sprintf("Data will be published to %s but not consumed", port.ConnectionID),
			}
		} else {
			suggestions = []string{"This port is optional and can remain unconnected"}
		}
	case flowgraph.IssueOptionalAPIUnused:
		suggestions = []string{"This API port is optional"}
	case flowgraph.IssueOptionalIndexUnwatched:
		suggestions = []string{"KV index ports are optional observation points"}
	default:
		suggestions = []string{}
	}
	return Finding{
		Type: TypeOrphanedPort, Severity: severity,
		Component:   port.ComponentName,
		Port:        port.PortName,
		Message:     fmt.Sprintf("%s port '%s' (%s): %s", port.Direction, port.PortName, port.Pattern, port.Issue),
		Suggestions: suggestions,
	}
}

// interfaceFindings checks the interface contract on every derived edge: two
// declared types that are equal are compatible, two that differ are an error,
// and a source without a contract feeding a target that requires one is a
// warning.
func interfaceFindings(declarations []component.Declaration, graph *flowgraph.FlowGraph) []Finding {
	// Port (instance, name and direction) → interface type. A component may
	// name an input and an output alike, so the direction keeps the two
	// lanes' contracts apart.
	contracts := make(map[flowgraph.ComponentPortRef]string)
	for _, declaration := range declarations {
		for index, port := range declaration.InputPorts {
			contracts[flowgraph.ComponentPortRef{
				ComponentName: declaration.InstanceName, PortName: port.Name, Direction: component.DirectionInput,
			}] = interfaceType(declaration.InputFacts, index)
		}
		for index, port := range declaration.OutputPorts {
			contracts[flowgraph.ComponentPortRef{
				ComponentName: declaration.InstanceName, PortName: port.Name, Direction: component.DirectionOutput,
			}] = interfaceType(declaration.OutputFacts, index)
		}
	}

	var findings []Finding
	for _, edge := range graph.GetEdges() {
		sourceType, ok := contracts[edge.From]
		if !ok {
			continue
		}
		targetType, ok := contracts[edge.To]
		if !ok {
			continue
		}
		componentPair := fmt.Sprintf("%s → %s", edge.From.ComponentName, edge.To.ComponentName)
		portPair := fmt.Sprintf("%s → %s", edge.From.PortName, edge.To.PortName)
		switch {
		case targetType != "" && sourceType != "" && sourceType != targetType:
			findings = append(findings, Finding{
				Type: TypeInterfaceMismatch, Severity: severityOf(TypeInterfaceMismatch, nil),
				Component: componentPair, Port: portPair,
				Message: fmt.Sprintf(
					"Interface mismatch: source port '%s' provides '%s' but target port '%s' requires '%s'",
					edge.From.PortName, sourceType, edge.To.PortName, targetType),
				Suggestions: []string{
					"Check that connected components have compatible interfaces",
					"Verify port interface contracts in component documentation",
					fmt.Sprintf("Source provides: %s", sourceType),
					fmt.Sprintf("Target requires: %s", targetType),
				},
			})
		case targetType != "" && sourceType == "":
			findings = append(findings, Finding{
				Type: TypeMissingInterface, Severity: severityOf(TypeMissingInterface, nil),
				Component: componentPair, Port: portPair,
				Message: fmt.Sprintf(
					"Source port '%s' does not declare an interface, but target port '%s' requires '%s'",
					edge.From.PortName, edge.To.PortName, targetType),
				Suggestions: []string{
					"Verify that source component produces compatible data",
					"Check component documentation for interface contracts",
					fmt.Sprintf("Target requires: %s", targetType),
				},
			})
		}
	}
	return findings
}

func interfaceType(facts []component.PortFacts, index int) string {
	if index >= len(facts) {
		return ""
	}
	if contract, ok := facts[index].Interface(); ok {
		return contract.Type
	}
	return ""
}
