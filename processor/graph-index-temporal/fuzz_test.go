package graphindextemporal

import (
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/errs"
)

// The usable range of a number of Unix seconds, written out here rather than read from the
// package: 0000-01-01T00:00:00Z, included, to 10000-01-01T00:00:00Z, not.
const (
	oracleFirstUnix = -62167219200
	oracleEndUnix   = 253402300800
)

// FuzzObservationTime feeds an observation's stored JSON value to the time rule, decoded as a
// stored entity's triple object is. Whatever arrives, the rule does not panic. Whether a number is
// accepted is decided here from its range alone, before any conversion: finite and from
// oracleFirstUnix up to, not including, oracleEndUnix. An accepted number is at its value rounded to
// the nanosecond. Anything that is neither a number nor a string is refused. Every accepted value
// is in UTC, lies in years 0 to 9999, marshals as a graph.TemporalHit, and round-trips through that
// JSON; an accepted string is the instant time.Time decodes from it.
func FuzzObservationTime(f *testing.F) {
	for _, seed := range []string{
		// Accepted.
		`"2026-12-08T10:00:00+02:00"`, `"2026-12-08T10:00:00.123456789Z"`, `1700000000.5`, `-1.25`,
		`"0000-01-01T00:00:00Z"`, `"9999-12-31T23:59:59.999999999Z"`, `-62167219200`, `253402300799.99997`,
		// Refused.
		`"2026-12-08"`, `"2026-12-08 10:00:00Z"`, `"10000-01-01T00:00:00Z"`, `"9999-12-31T23:00:00-02:00"`,
		`"0000-01-01T00:30:00+01:00"`, `"yesterday"`, `""`, `1e19`, `-1e19`, `253402300800`, `-62167219201`,
		`1e308`, `true`, `null`, `{"t":1}`, `[1]`,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		var object any
		if err := json.Unmarshal(raw, &object); err != nil {
			return // not a value a stored entity can hold
		}
		at, ok := observationTime(object)
		switch v := object.(type) {
		case float64:
			inRange := !math.IsNaN(v) && v >= oracleFirstUnix && v < oracleEndUnix
			if ok != inRange {
				t.Fatalf("number %v: accepted %t; its range says %t", v, ok, inRange)
			}
			// An accepted number is at its value rounded to the nanosecond: measured from its whole
			// seconds, which the range keeps far inside int64, the time is at most half a
			// nanosecond away, with room for the float64 product's own rounding.
			if ok {
				whole := math.Floor(v)
				off := float64(at.Unix()-int64(whole))*1e9 + float64(at.Nanosecond()) - (v-whole)*1e9
				if math.Abs(off) > 0.501 {
					t.Fatalf("number %v: at %s, %v ns from it; want the nearest nanosecond", v, at.Format(time.RFC3339Nano), off)
				}
			}
		case string:
			if ok {
				var decoded time.Time
				if err := decoded.UnmarshalText([]byte(v)); err != nil || !decoded.Equal(at) {
					t.Fatalf("string %q: accepted at %s; time.Time decodes %s, %v", v, at.Format(time.RFC3339Nano), decoded, err)
				}
			}
		default:
			if ok {
				t.Fatalf("%s: accepted at %s; want only numbers and strings", raw, at)
			}
		}
		if !ok {
			return
		}
		if at.Location() != time.UTC || at.Year() < 0 || at.Year() > 9999 {
			t.Fatalf("%s: accepted at %s in %s; want UTC, years 0 to 9999", raw, at.Format(time.RFC3339Nano), at.Location())
		}
		hit, err := json.Marshal(graph.TemporalHit{EntityID: "c360.time.test.plant.sensor.a", Time: at})
		if err != nil {
			t.Fatalf("%s: accepted at %s, which a reply cannot write: %v", raw, at, err)
		}
		var back graph.TemporalHit
		if err := json.Unmarshal(hit, &back); err != nil || !back.Time.Equal(at) {
			t.Fatalf("%s: %s reads back as %s, %v", raw, hit, back.Time, err)
		}
	})
}

// FuzzRangeRequest feeds bytes a caller sends on the range verb to the request check. Whatever
// arrives, it does not panic, nor does the match it returns; a refusal is class invalid,
// invalid_request; and an accepted request keeps every rule the spec states, read back from the
// bytes with a decoder of the test's own: both times set, the start not after the end, and a limit
// of 1 to 1,000 once 0 is taken as 100.
func FuzzRangeRequest(f *testing.F) {
	for _, seed := range []string{
		// Accepted.
		`{"start_time":"2026-12-08T10:00:00Z","end_time":"2026-12-08T11:00:00Z"}`,
		`{"start_time":"2026-12-08T10:00:00Z","end_time":"2026-12-08T10:00:00Z","limit":1000,"min_revision":7}`,
		`{"start_time":"2026-12-08T12:00:00+02:00","end_time":"2026-12-08T10:00:00Z","limit":1}`,
		// Refused.
		`{"end_time":"2026-12-08T11:00:00Z"}`,
		`{"start_time":null,"end_time":"2026-12-08T11:00:00Z"}`,
		`{"start_time":"0001-01-01T00:00:00Z","end_time":"2026-12-08T11:00:00Z"}`,
		`{"start_time":"2026-12-08T11:00:00.000000001Z","end_time":"2026-12-08T11:00:00Z"}`,
		`{"start_time":"2026-12-08T10:00:00Z","end_time":"2026-12-08T11:00:00Z","limit":-1}`,
		`{"start_time":"2026-12-08T10:00:00Z","end_time":"2026-12-08T11:00:00Z","limit":1001}`,
		`{"start_time":"2026-12-08","end_time":"2026-12-09"}`,
		`{"startTime":"2026-12-08T10:00:00Z"}`,
		`{"start_time":"2026-12-08T10:00:00Z","end_time":"2026-12-08T11:00:00Z"} {}`,
		``, `null`, `[]`, `{`,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		q, err := parseRange(data)
		if err != nil {
			var refused *errs.ClassifiedError
			if !errors.As(err, &refused) || refused.Class != errs.ErrorInvalid || refused.Code != graph.ErrorCodeInvalidRequest {
				t.Fatalf("parseRange(%q) = %v; want class invalid, invalid_request", data, err)
			}
			return
		}
		var req struct {
			StartTime time.Time `json:"start_time"`
			EndTime   time.Time `json:"end_time"`
			Limit     int       `json:"limit"`
		}
		if err := json.Unmarshal(data, &req); err != nil {
			t.Fatalf("parseRange(%q) accepted bytes a plain decode refuses: %v", data, err)
		}
		if req.StartTime.IsZero() || req.EndTime.IsZero() || req.StartTime.After(req.EndTime) {
			t.Fatalf("parseRange(%q) accepted start %s, end %s", data, req.StartTime, req.EndTime)
		}
		want := req.Limit
		if want == 0 {
			want = 100
		}
		if want < 1 || want > 1000 || q.limit != want {
			t.Fatalf("parseRange(%q) accepted with limit %d; the request says %d", data, q.limit, req.Limit)
		}
		if !q.match(req.StartTime) || !q.match(req.EndTime) || q.match(req.EndTime.Add(time.Nanosecond)) {
			t.Fatalf("parseRange(%q): the match does not hold both ends and only them", data)
		}
	})
}
