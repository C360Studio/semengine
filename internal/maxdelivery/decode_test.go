package maxdelivery

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// noticePrefix is the subject prefix the server publishes max-deliver notices under, spelled here
// apart from the package's constant so a drift in either fails.
const noticePrefix = "$JS.EVENT.ADVISORY.CONSUMER.MAX_DELIVERIES"

const validAdvisoryJSON = `{
  "type":"io.nats.jetstream.advisory.v1.max_deliver",
  "id":"WJpCJQ1vC4I7YyFGMjmH9h",
  "timestamp":"2026-08-12T12:00:00Z",
  "stream":"OBJECTSTORE_WRITES",
  "consumer":"objectstore-main",
  "stream_seq":42,
  "deliveries":3,
  "domain":"production"
}`

const validAdvisorySubject = noticePrefix + ".OBJECTSTORE_WRITES.objectstore-main"

func TestDecodeAdvisory(t *testing.T) {
	t.Parallel()
	// MAX_DELIVERY_EVENTS is sized in config/streams.go for notices of about this size.
	require.LessOrEqual(t, len(validAdvisoryJSON), 512,
		"the capture stream's size bound assumes a notice of at most 512 bytes")

	tests := []struct {
		name    string
		subject string
		body    string
		want    advisory
		reason  decodeErrorReason
	}{
		{
			name:    "valid notice",
			subject: validAdvisorySubject,
			body:    validAdvisoryJSON,
			want: advisory{
				Type: "io.nats.jetstream.advisory.v1.max_deliver", ID: "WJpCJQ1vC4I7YyFGMjmH9h",
				Timestamp: time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC),
				Stream:    "OBJECTSTORE_WRITES", Consumer: "objectstore-main",
				StreamSequence: 42, Deliveries: 3, Domain: "production",
			},
		},
		{
			name: "malformed JSON", subject: noticePrefix + ".S.C",
			body: `{`, reason: "malformed",
		},
		{
			name: "another notice type", subject: noticePrefix + ".S.C",
			body:   `{"type":"io.nats.jetstream.advisory.v1.nak","id":"x","timestamp":"2026-08-12T12:00:00Z","stream":"S","consumer":"C","stream_seq":1,"deliveries":1}`,
			reason: "wrong_type",
		},
		{
			name: "missing stream sequence", subject: noticePrefix + ".S.C",
			body:   `{"type":"io.nats.jetstream.advisory.v1.max_deliver","id":"x","timestamp":"2026-08-12T12:00:00Z","stream":"S","consumer":"C","stream_seq":0,"deliveries":1}`,
			reason: "missing_field",
		},
		{
			name: "subject names another stream", subject: noticePrefix + ".OTHER.C",
			body:   `{"type":"io.nats.jetstream.advisory.v1.max_deliver","id":"x","timestamp":"2026-08-12T12:00:00Z","stream":"S","consumer":"C","stream_seq":1,"deliveries":1}`,
			reason: "subject_mismatch",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := decodeAdvisory(tt.subject, []byte(tt.body))
			if tt.reason != "" {
				require.Error(t, err)
				assert.Equal(t, tt.reason, decodeReason(err))
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

// FuzzDecodeAdvisory holds decodeAdvisory to its contract on any subject and body: it never
// panics; a notice it accepts is a max-deliver notice with every required field set and a subject
// naming its stream and consumer; a notice it refuses carries one of the four reasons.
func FuzzDecodeAdvisory(f *testing.F) {
	seeds := []struct{ subject, body string }{
		{validAdvisorySubject, validAdvisoryJSON},
		// Accepted with no domain.
		{noticePrefix + ".S.C", `{"type":"io.nats.jetstream.advisory.v1.max_deliver","id":"x","timestamp":"2026-08-12T12:00:00Z","stream":"S","consumer":"C","stream_seq":1,"deliveries":1}`},
		// malformed
		{noticePrefix + ".S.C", `{`},
		{noticePrefix + ".S.C", ``},
		{noticePrefix + ".S.C", `{"stream_seq":-1}`},
		{noticePrefix + ".S.C", `{"timestamp":"yesterday"}`},
		// wrong_type
		{noticePrefix + ".S.C", `{}`},
		{noticePrefix + ".S.C", `{"type":"io.nats.jetstream.advisory.v1.nak","id":"x","timestamp":"2026-08-12T12:00:00Z","stream":"S","consumer":"C","stream_seq":1,"deliveries":1}`},
		// missing_field, one field at a time
		{noticePrefix + ".S.C", `{"type":"io.nats.jetstream.advisory.v1.max_deliver","timestamp":"2026-08-12T12:00:00Z","stream":"S","consumer":"C","stream_seq":1,"deliveries":1}`},
		{noticePrefix + ".S.C", `{"type":"io.nats.jetstream.advisory.v1.max_deliver","id":"x","stream":"S","consumer":"C","stream_seq":1,"deliveries":1}`},
		{noticePrefix + ".S.C", `{"type":"io.nats.jetstream.advisory.v1.max_deliver","id":"x","timestamp":"2026-08-12T12:00:00Z","consumer":"C","stream_seq":1,"deliveries":1}`},
		{noticePrefix + ".S.C", `{"type":"io.nats.jetstream.advisory.v1.max_deliver","id":"x","timestamp":"2026-08-12T12:00:00Z","stream":"S","stream_seq":1,"deliveries":1}`},
		{noticePrefix + ".S.C", `{"type":"io.nats.jetstream.advisory.v1.max_deliver","id":"x","timestamp":"2026-08-12T12:00:00Z","stream":"S","consumer":"C","deliveries":1}`},
		{noticePrefix + ".S.C", `{"type":"io.nats.jetstream.advisory.v1.max_deliver","id":"x","timestamp":"2026-08-12T12:00:00Z","stream":"S","consumer":"C","stream_seq":1}`},
		// subject_mismatch
		{noticePrefix + ".S.OTHER", `{"type":"io.nats.jetstream.advisory.v1.max_deliver","id":"x","timestamp":"2026-08-12T12:00:00Z","stream":"S","consumer":"C","stream_seq":1,"deliveries":1}`},
		{noticePrefix + ".S.C.extra", `{"type":"io.nats.jetstream.advisory.v1.max_deliver","id":"x","timestamp":"2026-08-12T12:00:00Z","stream":"S","consumer":"C","stream_seq":1,"deliveries":1}`},
		{"", `{"type":"io.nats.jetstream.advisory.v1.max_deliver","id":"x","timestamp":"2026-08-12T12:00:00Z","stream":"S","consumer":"C","stream_seq":1,"deliveries":1}`},
	}
	for _, seed := range seeds {
		f.Add(seed.subject, []byte(seed.body))
	}

	reasons := map[decodeErrorReason]bool{
		"malformed": true, "wrong_type": true, "missing_field": true, "subject_mismatch": true,
	}
	f.Fuzz(func(t *testing.T, subject string, body []byte) {
		got, err := decodeAdvisory(subject, body)
		if err != nil {
			var refused *decodeError
			if !errors.As(err, &refused) {
				t.Fatalf("refusal %v is not a decodeError", err)
			}
			if !reasons[refused.reason] {
				t.Fatalf("refusal reason %q is not one of the four", refused.reason)
			}
			return
		}
		if got.Type != "io.nats.jetstream.advisory.v1.max_deliver" {
			t.Fatalf("accepted type %q", got.Type)
		}
		if got.ID == "" || got.Stream == "" || got.Consumer == "" {
			t.Fatalf("accepted a notice with an empty ID, stream or consumer: %+v", got)
		}
		if got.Timestamp.IsZero() || got.StreamSequence == 0 || got.Deliveries == 0 {
			t.Fatalf("accepted a notice with a zero time, sequence or delivery count: %+v", got)
		}
		if want := noticePrefix + "." + got.Stream + "." + got.Consumer; subject != want {
			t.Fatalf("accepted subject %q, want %q", subject, want)
		}
	})
}
