// Package maxdelivery counts and logs each message a JetStream consumer stops delivering at its
// delivery limit, from the server's notices kept in MAX_DELIVERY_EVENTS.
package maxdelivery

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const (
	// captureStreamName is the stream config.StreamsManager.EnsureStreams creates to keep the
	// server's max-deliver notices. It is fixed: the observer binds to it and never creates it.
	captureStreamName = "MAX_DELIVERY_EVENTS"

	// advisorySubjectPrefix is the subject the server publishes a max-deliver notice under,
	// followed by the stream and the consumer that gave up on the message.
	advisorySubjectPrefix = "$JS.EVENT.ADVISORY.CONSUMER.MAX_DELIVERIES"
	advisoryType          = "io.nats.jetstream.advisory.v1.max_deliver"
)

// decodeErrorReason is why a stored event is not a usable max-deliver notice. Its values are the
// reason label of the decode-error counter, so they stay few and fixed.
type decodeErrorReason string

const (
	decodeMalformed       decodeErrorReason = "malformed"
	decodeWrongType       decodeErrorReason = "wrong_type"
	decodeMissingField    decodeErrorReason = "missing_field"
	decodeSubjectMismatch decodeErrorReason = "subject_mismatch"
)

// advisory is the part of the server's max-deliver notice the observer counts and logs.
type advisory struct {
	Type           string    `json:"type"`
	ID             string    `json:"id"`
	Timestamp      time.Time `json:"timestamp"`
	Stream         string    `json:"stream"`
	Consumer       string    `json:"consumer"`
	StreamSequence uint64    `json:"stream_seq"`
	Deliveries     uint64    `json:"deliveries"`
	Domain         string    `json:"domain,omitempty"`
}

// decodeError is a refused notice and its reason.
type decodeError struct {
	reason decodeErrorReason
	err    error
}

func (e *decodeError) Error() string { return e.err.Error() }
func (e *decodeError) Unwrap() error { return e.err }

// decodeReason reads the reason decodeAdvisory gave err. Any other error counts as malformed.
func decodeReason(err error) decodeErrorReason {
	var target *decodeError
	if errors.As(err, &target) {
		return target.reason
	}
	return decodeMalformed
}

// decodeAdvisory decodes one stored event. It refuses an event that is not JSON, is another
// notice type, lacks a field the log record or the counter needs, or whose subject names another
// stream or consumer than its body, since such an event cannot be counted against the right
// consumer.
func decodeAdvisory(subject string, data []byte) (advisory, error) {
	var event advisory
	if err := json.Unmarshal(data, &event); err != nil {
		return advisory{}, &decodeError{reason: decodeMalformed, err: fmt.Errorf("decode advisory JSON: %w", err)}
	}
	if event.Type != advisoryType {
		return advisory{}, &decodeError{
			reason: decodeWrongType,
			err:    fmt.Errorf("advisory type %q, want %q", event.Type, advisoryType),
		}
	}
	if event.ID == "" || event.Timestamp.IsZero() || event.Stream == "" || event.Consumer == "" ||
		event.StreamSequence == 0 || event.Deliveries == 0 {
		return advisory{}, &decodeError{
			reason: decodeMissingField,
			err: fmt.Errorf("max-delivery advisory omits a required field: id=%t timestamp=%t stream=%t "+
				"consumer=%t stream_seq=%d deliveries=%d",
				event.ID != "", !event.Timestamp.IsZero(), event.Stream != "", event.Consumer != "",
				event.StreamSequence, event.Deliveries),
		}
	}

	wantSubject := advisorySubjectPrefix + "." + event.Stream + "." + event.Consumer
	if subject != wantSubject {
		return advisory{}, &decodeError{
			reason: decodeSubjectMismatch,
			err:    fmt.Errorf("advisory subject %q disagrees with its body's %q", subject, wantSubject),
		}
	}
	return event, nil
}
