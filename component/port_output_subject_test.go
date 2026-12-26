package component

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/c360studio/semengine/pkg/errs"
)

// systemSubjects are subjects a message must not be sent to: a key-value bucket's, an object
// store's, a bucket's through a JetStream domain, and one of the server's own.
var systemSubjects = []string{
	"$KV.ENTITY_STATES.a", "$O.CONTENT.M.a", "$JS.edge.API.$KV.ENTITY_STATES.a", "$SYS.a",
}

// subjectPorts returns one port configuration of each kind that carries NATS subjects, with subject
// in the field named by the key.
func subjectPorts(subject string) map[PortKind]struct {
	field  string
	config Portable
} {
	return map[PortKind]struct {
		field  string
		config Portable
	}{
		PortKindNATS:        {"subject", NATSPort{Subject: subject}},
		PortKindNATSRequest: {"subject", NATSRequestPort{Subject: subject}},
		PortKindJetStream:   {"subjects[1]", JetStreamPort{StreamName: "S", Subjects: []string{"ok.a", subject}}},
	}
}

// An output port on a subject that starts with a dollar sign is refused, whatever its kind and
// whichever of its subjects it is, by an invalid-class error naming port, kind, field and subject.
func TestResolveRefusesSystemOutputSubjects(t *testing.T) {
	for _, subject := range systemSubjects {
		for kind, port := range subjectPorts(subject) {
			t.Run(string(kind)+" "+subject, func(t *testing.T) {
				_, err := (PortDefinition{Name: "out", Config: port.config}).Resolve(DirectionOutput)
				if err == nil {
					t.Fatal("Resolve succeeded")
				}
				for _, want := range []string{`port "out"`, fmt.Sprintf("kind %q", kind), fmt.Sprintf("field %q", port.field), fmt.Sprintf("%q", subject)} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error = %q, want %s", err, want)
					}
				}
				var classified *errs.ClassifiedError
				if !errors.As(err, &classified) || classified.Class != errs.ErrorInvalid {
					t.Errorf("error = %#v, want the invalid class", err)
				}
			})
		}
	}
}

// The same subjects stay open to an input port, which only listens, and an output port may hold a
// dollar sign anywhere but at the start.
func TestResolveAcceptsOtherSubjects(t *testing.T) {
	accepted := map[Direction][]string{
		DirectionInput:  append([]string{"$JS.EVENT.ADVISORY.CONSUMER.MAX_DELIVERIES.>"}, systemSubjects...),
		DirectionOutput: {"KV.a", "a.$KV.b", "*.a"},
	}
	for direction, subjects := range accepted {
		for _, subject := range subjects {
			for kind, port := range subjectPorts(subject) {
				t.Run(string(direction)+" "+string(kind)+" "+subject, func(t *testing.T) {
					if _, err := (PortDefinition{Name: "p", Config: port.config}).Resolve(direction); err != nil {
						t.Fatalf("Resolve: %v", err)
					}
				})
			}
		}
	}
}
