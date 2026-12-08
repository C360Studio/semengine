package graphindextemporal

import (
	"errors"
	"strings"
	"testing"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/errs"
)

// requireInvalid fails unless err is class invalid, code invalid_request, and its text holds want.
func requireInvalid(t *testing.T, what string, err error, want string) {
	t.Helper()
	var refused *errs.ClassifiedError
	if !errors.As(err, &refused) || refused.Class != errs.ErrorInvalid || refused.Code != graph.ErrorCodeInvalidRequest {
		t.Fatalf("%s: %v; want class invalid, code %s", what, err, graph.ErrorCodeInvalidRequest)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("%s: %v; want it to say %q", what, err, want)
	}
}

// TestRangeRequestRefusals: each rule of a range request refuses class invalid, invalid_request,
// naming what is wrong: an unknown key, malformed JSON, a start_time or end_time that is absent,
// null or the zero time (naming the key), a start after the end, and a limit outside 0 to 1,000.
// The handler runs these checks before anything else (TestChecksBeforePosition). The edges of each
// rule are accepted: a start equal to the end, a start one nanosecond before it, and the limits 0,
// 1 and 1,000.
func TestRangeRequestRefusals(t *testing.T) {
	const start, end = `"start_time":"2026-12-08T10:00:00Z"`, `"end_time":"2026-12-08T11:00:00Z"`
	for _, tc := range []struct{ body, want string }{
		{`{` + start + `,` + end + `,"startTime":"2026-12-08T10:00:00Z"}`, `"startTime"`},
		{`{` + start + `,`, "invalid request"},
		{`{` + end + `}`, "start_time is required"},
		{`{"start_time":null,` + end + `}`, "start_time is required"},
		{`{"start_time":"0001-01-01T00:00:00Z",` + end + `}`, "start_time is required"},
		{`{` + start + `}`, "end_time is required"},
		{`{` + start + `,"end_time":null}`, "end_time is required"},
		{`{}`, "start_time is required"},
		{`{"start_time":"2026-12-08T11:00:01Z",` + end + `}`, "is after end_time"},
		{`{"start_time":"2026-12-08T11:00:00.000000001Z",` + end + `}`, "is after end_time"},
		{`{"start_time":"2026-12-08T12:00:00+02:00","end_time":"2026-12-08T09:59:59Z"}`, "is after end_time"},
		{`{"start_time":"2026-12-08","end_time":"2026-12-09"}`, "invalid request"},
		{`{` + start + `,` + end + `,"limit":-1}`, "limit -1"},
		{`{` + start + `,` + end + `,"limit":1001}`, "limit 1001"},
		{`{` + start + `,` + end + `,"limit":1.5}`, "invalid request"},
	} {
		_, err := parseRange([]byte(tc.body))
		requireInvalid(t, tc.body, err, tc.want)
	}
	for _, body := range []string{
		`{"start_time":"2026-12-08T10:00:00Z","end_time":"2026-12-08T10:00:00Z"}`,
		`{"start_time":"2026-12-08T10:59:59.999999999Z",` + end + `}`,
		`{"start_time":"2026-12-08T12:00:00+02:00","end_time":"2026-12-08T10:00:00Z"}`,
		`{"start_time":"0000-01-01T00:00:00Z","end_time":"9999-12-31T23:59:59.999999999Z","min_revision":7}`,
	} {
		if _, err := parseRange([]byte(body)); err != nil {
			t.Errorf("%s refused: %v", body, err)
		}
	}
	for limit, want := range map[int]int{0: 100, 1: 1, 1000: 1000} {
		q, err := parseRange([]byte(`{` + start + `,` + end + `,"limit":` + jsonInt(limit) + `}`))
		if err != nil || q.limit != want {
			t.Errorf("limit %d = %d, %v; want %d", limit, q.limit, err, want)
		}
	}
}

// TestChecksBeforeStart: the range handler checks its request before it asks the follower for
// its position. The component here is built and never started, so it has no follower: a handler
// that asked for the position before its checks would fail on the missing follower instead of
// refusing the request. Each kind of check is one row: the strict decode, a missing time, the
// order of the times, and the limit. TestChecksBeforePosition checks the same on a started
// component whose initial build has not completed.
func TestChecksBeforeStart(t *testing.T) {
	c, err := createFromJSON(t, `{}`)
	if err != nil {
		t.Fatalf("CreateGraphIndexTemporal: %v", err)
	}
	const start, end = `"start_time":"2026-12-08T10:00:00Z"`, `"end_time":"2026-12-08T11:00:00Z"`
	for _, tc := range []struct{ body, want string }{
		{`{` + start + `,` + end + `,"nope":1}`, `"nope"`},
		{`{` + end + `}`, "start_time is required"},
		{`{"start_time":"2026-12-08T12:00:00Z",` + end + `}`, "is after end_time"},
		{`{` + start + `,` + end + `,"limit":1001}`, "limit 1001"},
	} {
		reply, err := c.handleRange(t.Context(), []byte(tc.body))
		requireInvalid(t, tc.body, err, tc.want)
		if reply != nil {
			t.Fatalf("%s: reply %s; want none", tc.body, reply)
		}
	}
}
