package graphgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/c360studio/semengine/pkg/errs"
)

// limited returns a running gateway with max_response_bytes at limit, answering from r, or from its own resolvers
// when r is nil.
func limited(t *testing.T, limit int, r *recorder) *Component {
	t.Helper()
	c := startUnconnected(t, `{"max_response_bytes":`+strconv.Itoa(limit)+`}`)
	if r != nil {
		c.resolvers = r.resolvers()
	}
	return c
}

func postQuery(t *testing.T, c *Component, query string, vars map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		t.Fatal(err)
	}
	return serve(t, c, http.MethodPost, string(body))
}

// requireSizeRefusal fails unless rec is HTTP 400 with one error naming max_response_bytes and limit, and nothing
// else in the body.
func requireSizeRefusal(t *testing.T, rec *httptest.ResponseRecorder, limit int) {
	t.Helper()
	var got map[string][]map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("%d %.300q, want only a list of errors holding only text (%v)", rec.Code, rec.Body, err)
	}
	if rec.Code != http.StatusBadRequest || len(got) != 1 || len(got["errors"]) != 1 || len(got["errors"][0]) != 1 {
		t.Fatalf("%d %.300q, want 400 with one error and nothing else", rec.Code, rec.Body)
	}
	if m := got["errors"][0]["message"]; !strings.Contains(m, "max_response_bytes") || !strings.Contains(m, strconv.Itoa(limit)) {
		t.Fatalf("error %q does not name max_response_bytes and %d", m, limit)
	}
}

// requireBoundary fails unless query is answered with the same status and body when the limit is the body's own
// size, and with the size refusal one byte below it. It returns the body.
func requireBoundary(t *testing.T, r *recorder, status int, query string) string {
	t.Helper()
	free := postQuery(t, limited(t, 0, r), query, nil)
	if free.Code != status {
		t.Fatalf("%d %s, want %d", free.Code, free.Body, status)
	}
	size := free.Body.Len()
	if at := postQuery(t, limited(t, size, r), query, nil); at.Code != status || at.Body.String() != free.Body.String() {
		t.Errorf("at a limit of its own size, %d: %d %s, want %d %s", size, at.Code, at.Body, status, free.Body)
	}
	requireSizeRefusal(t, postQuery(t, limited(t, size-1, r), query, nil), size-1)
	return free.Body.String()
}

// TestResponseLimit: an answer of exactly max_response_bytes is served, and one byte more is the size refusal,
// for each root field, with the damaged count, and with an error in the answer.
func TestResponseLimit(t *testing.T) {
	r := &recorder{
		replies: map[string]any{
			"entity": exactEntityReply(),
			"entitiesByPrefix": map[string]any{"total": 2, "next_cursor": nil, "entities": []any{
				map[string]any{"id": "a", "triples": []any{}}, map[string]any{"id": "b", "triples": []any{}}}},
			"entitiesByPredicate": map[string]any{"entities": []any{"a", "<b>", `"c"`}},
			"pathSearch": map[string]any{"truncated": false, "entities": []any{},
				"paths": []any{[]any{}, []any{map[string]any{"from": "b", "predicate": "p.q.r", "to": "a"}}}},
		},
		damaged: map[string]int{"pathSearch": 3},
	}
	for name, tc := range map[string]struct{ query, want string }{
		"entity": {`{ __typename entity(id: "x") { kvRevision entity { triples { object source } id } } }`,
			`{"data":{"__typename":"Query","entity":{"kvRevision":7,"entity":{"triples":[{"object":"c360.platform.graph.test.entity.b",` +
				`"source":null}],"id":"c360.platform.graph.test.entity.a"}}}}`},
		"entitiesByPrefix": {`{ p: entitiesByPrefix(prefix: "") { total next_cursor entities { id triples { subject } } } }`,
			`{"data":{"p":{"total":2,"next_cursor":null,"entities":[{"id":"a","triples":[]},{"id":"b","triples":[]}]}}}`},
		"entitiesByPredicate": {`{ entitiesByPredicate(predicate: "a.b.c") { entities } }`,
			`{"data":{"entitiesByPredicate":{"entities":["a","\u003cb\u003e","\"c\""]}}}`},
		"pathSearch": {`{ pathSearch(startEntity: "a", direction: "both", maxDepth: 1) { paths { to from } truncated } }`,
			`{"data":{"pathSearch":{"paths":[[],[{"to":"a","from":"b"}]],"truncated":false}},"extensions":{"damagedEntities":3}}`},
		"an empty selection": {`{ entity(id: "x") { entity { triples { subject @skip(if: true) } } } }`,
			`{"data":{"entity":{"entity":{"triples":[{}]}}}}`},
	} {
		t.Run(name, func(t *testing.T) {
			if got := requireBoundary(t, r, http.StatusOK, tc.query); got != tc.want+"\n" {
				t.Errorf("body\n got %s\nwant %s", got, tc.want)
			}
		})
	}

	// The class and code are added after the answer's data is built, and count.
	t.Run("a refusal by the graph", func(t *testing.T) {
		refusal := errs.ClassifiedCode(errs.ErrorInvalid, "entity_not_found", errors.New("no such entity"))
		got := requireBoundary(t, &recorder{errs: map[string]error{"entity": refusal}}, http.StatusOK,
			`{ __typename entity(id: "x") { kvRevision } }`)
		if !strings.HasPrefix(got, `{"data":{"__typename":"Query","entity":null},"errors":[`) || !strings.Contains(got, "entity_not_found") {
			t.Errorf("body %s, want the field null and the code", got)
		}
	})
}

// TestErrorListLimit: the list of errors of a refused query is counted as it is sent, with its locations and
// escaped characters. It is served whole at exactly the limit, and is the size refusal one byte below.
func TestErrorListLimit(t *testing.T) {
	r := &recorder{}
	got := requireBoundary(t, r, http.StatusBadRequest,
		`{ entity(id: "x") { nosuch } entitiesByPrefix(prefix: "", limit: "<a>") { total } }`)
	var body struct {
		Errors []struct{ Locations []any }
	}
	if err := json.Unmarshal([]byte(got), &body); err != nil || len(body.Errors) != 2 ||
		len(body.Errors[0].Locations) != 1 || len(body.Errors[1].Locations) != 1 {
		t.Fatalf("body %s, want two errors with a location each (%v)", got, err)
	}
	for _, escaped := range []string{`\"nosuch\"`, `\u003ca\u003e`} {
		if !strings.Contains(got, escaped) {
			t.Errorf("body %s does not hold %s, so the escaping is not tested", got, escaped)
		}
	}
	// Smaller than any list of errors: the query must not pass for a valid one.
	requireSizeRefusal(t, postQuery(t, limited(t, 1, r), `{ entity(id: "x") { nosuch } }`, nil), 1)
	if len(r.called) != 0 {
		t.Errorf("a refused query reached resolvers %v", r.called)
	}
}

// TestResponseLimitArgumentRefusal: a refused argument drops the data, so its error is counted alone, whatever the
// query selects before it.
func TestResponseLimitArgumentRefusal(t *testing.T) {
	long := strings.Repeat("a", 5000)
	query := `query($p: [String]) { ` + long + `: __typename
		pathSearch(startEntity: "a", direction: "outgoing", maxDepth: 1, predicates: $p) { truncated } }`
	vars := map[string]any{"p": []any{nil}}
	rec := postQuery(t, limited(t, 1000, nil), query, vars)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "predicates") || strings.Contains(rec.Body.String(), `"data"`) {
		t.Errorf("%d %.300s, want 400 naming predicates and no data", rec.Code, rec.Body)
	}
	requireSizeRefusal(t, postQuery(t, limited(t, 20, nil), query, vars), 20)
}

// TestResponseLimitLateMisfit: a value that does not fit the schema leaves its root field null when it comes before
// the limit, and what was written of the field does not count. When the limit comes first the answer is the size
// refusal.
func TestResponseLimitLateMisfit(t *testing.T) {
	reply := map[string]any{"kvRevision": uint64(1), "entity": map[string]any{"id": "x", "triples": []any{
		map[string]any{"subject": strings.Repeat("s", 5000)}, map[string]any{"subject": nil}}}}
	r := &recorder{replies: map[string]any{"entity": reply}, damaged: map[string]int{"entity": 2}}
	query := `{ before: __typename entity(id: "x") { entity { triples { subject } } } after: __typename }`

	rec := postQuery(t, limited(t, 10000, r), query, nil)
	want := `{"data":{"before":"Query","entity":null,"after":"Query"},"errors":[{"message":`
	if rec.Code != http.StatusOK || !json.Valid(rec.Body.Bytes()) || !strings.HasPrefix(rec.Body.String(), want) ||
		!strings.Contains(rec.Body.String(), `"path":["entity","entity","triples",1,"subject"]`) || strings.Contains(rec.Body.String(), "damagedEntities") {
		t.Errorf("%d %.500s, want 200 with entity null, an error at its path and no damaged count", rec.Code, rec.Body)
	}
	requireSizeRefusal(t, postQuery(t, limited(t, 1000, r), query, nil), 1000)
}

// TestResponseLimitStatus: at a limit of 1 the refusals made before a query is read keep their status. Every answer
// to a query is the size refusal, also where the graph gave no answer, which still counts as an error once.
func TestResponseLimitStatus(t *testing.T) {
	timeout := errs.ClassifiedCode(errs.ErrorTransient, "internal", &noAnswer{"graph.query.entity", context.DeadlineExceeded})
	lost := errs.ClassifiedCode(errs.ErrorTransient, "internal", &noAnswer{"graph.query.entity", errors.New("no responders")})
	refusal := errs.ClassifiedCode(errs.ErrorInvalid, "entity_not_found", errors.New("no such entity"))
	query := `{ entity(id: "x") { kvRevision } }`
	for name, tc := range map[string]struct {
		err     error
		without int // the status with the default limit
		counted int
	}{
		"a timeout":              {timeout, http.StatusGatewayTimeout, 1},
		"no responder":           {lost, http.StatusInternalServerError, 1},
		"a refusal by the graph": {refusal, http.StatusOK, 0},
		"an answer":              {nil, http.StatusOK, 0},
	} {
		t.Run(name, func(t *testing.T) {
			r := &recorder{replies: map[string]any{"entity": exactEntityReply()}, errs: map[string]error{"entity": tc.err}}
			if rec := postQuery(t, limited(t, 0, r), query, nil); rec.Code != tc.without {
				t.Fatalf("%d %s with the default limit, want %d", rec.Code, rec.Body, tc.without)
			}
			c := limited(t, 1, r)
			requireSizeRefusal(t, postQuery(t, c, query, nil), 1)
			if n := c.Health().ErrorCount; n != tc.counted {
				t.Errorf("ErrorCount = %d, want %d", n, tc.counted)
			}
		})
	}

	t.Run("before a query is read", func(t *testing.T) {
		c := startUnconnected(t, `{"max_response_bytes":1,"max_request_bytes":50}`)
		for _, tc := range []struct {
			method, body, want string
			status             int
		}{
			{http.MethodGet, "", "method not allowed", http.StatusMethodNotAllowed},
			{http.MethodPost, strings.Repeat(" ", 51), "max_request_bytes", http.StatusRequestEntityTooLarge},
			{http.MethodPost, "not json", "request body", http.StatusBadRequest},
			{http.MethodPost, "{} {}", "request body", http.StatusBadRequest},
			{http.MethodPost, "null", "request body", http.StatusBadRequest},
			{http.MethodPost, " \n null ", "request body", http.StatusBadRequest},
		} {
			rec := serve(t, c, tc.method, tc.body)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.want) || strings.Contains(rec.Body.String(), "max_response_bytes") {
				t.Errorf("%s %q: %d %s, want %d naming %s", tc.method, tc.body, rec.Code, rec.Body, tc.status, tc.want)
			}
		}
		// An empty object is a request, one without a query.
		requireSizeRefusal(t, serve(t, c, http.MethodPost, "{}"), 1)
		if n := c.Health().ErrorCount; n != 0 {
			t.Errorf("ErrorCount = %d, want 0", n)
		}
	})
}

// allocated is how many bytes of memory f allocates. No test of this package runs beside another.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// aliases selects body count times, each under its own name.
func aliases(name string, count int, body string) string {
	var b strings.Builder
	for i := range count {
		fmt.Fprintf(&b, "%s%d: %s ", name, i, body)
	}
	return b.String()
}

// TestResponseLimitStopsWork: building stops at the limit, so what a refused query allocates follows the limit and
// not the size its answer, or its list of errors, would have had.
func TestResponseLimitStopsWork(t *testing.T) {
	const limit = 1 << 20
	entity := func(triples int) *recorder {
		list := make([]any, triples)
		for i := range list {
			list[i] = map[string]any{"subject": "s"}
		}
		return &recorder{replies: map[string]any{"entity": map[string]any{"kvRevision": uint64(1),
			"entity": map[string]any{"id": "x", "triples": list}}}}
	}
	nested := func(outer int, last string) string {
		return `{ entity(id: "x") { ` + aliases("e", outer, "entity { ...E }") + `} } fragment E on Entity { ` +
			aliases("t", outer, "triples { ...T }") + `} fragment T on Triple { ` + last + ` }`
	}
	refusedCost := func(t *testing.T, r *recorder, query string) uint64 {
		t.Helper()
		return allocated(func() {
			if resp, _ := execute(t.Context(), r.resolvers(), request{Query: query}, limit); !resp.tooLarge {
				t.Fatalf("answered %d bytes with errors %.300v, want it stopped", len(resp.Data), resp.Errors)
			}
		})
	}
	for name, query := range map[string]string{
		// 16 x 16 x 20,000 bytes for each triple.
		"a long alias": nested(16, strings.Repeat("a", 20000)+": subject"),
		// 10 x 10 x 27 fields for each triple.
		"nested aliases": nested(10, aliases("s", 27, "subject")),
	} {
		t.Run(name, func(t *testing.T) {
			small, large := refusedCost(t, entity(100), query), refusedCost(t, entity(1000), query)
			if large > 2*small || large > 64*limit {
				t.Errorf("allocated %d bytes, and %d for a reply ten times as long; want about the same, near the limit %d", small, large, limit)
			}
		})
	}

	t.Run("a list of errors", func(t *testing.T) {
		// Longer names would make the library's search for similar field names slow.
		const nameSize = 200
		// Each of 31 operations reaches the 112 unknown fields, and each error holds the field's name.
		query := strings.Repeat("{ ...F } ", 31) + "fragment F on Query { " +
			strings.TrimSuffix(strings.ReplaceAll(aliases("u"+strings.Repeat("n", nameSize), 112, ""), ":", ""), " ") + " }"
		cost := func(limit int) (bytes uint64, list int) {
			bytes = allocated(func() {
				_, _, refusal := prepare(request{Query: query}, limit)
				list = len(refusal)
			})
			return bytes, list
		}
		whole, all := cost(1 << 30)
		stopped, left := cost(limit / 16)
		if all < 31*112 || left != 1 {
			t.Fatalf("%d errors without a limit and %d with it, want at least %d and 1", all, left, 31*112)
		}
		// The list holds the name of each error's field.
		if size := uint64(31 * 112 * nameSize); stopped > whole || whole-stopped < size {
			t.Errorf("allocated %d bytes without a limit and %d with it; want at least the %d of the list saved", whole, stopped, size)
		}
	})
}
