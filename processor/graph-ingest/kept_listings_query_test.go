package graphingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/graph"
)

// prefixPage is a reply of either prefix verb: the IDs it serves, in order, and its other fields.
type prefixPage struct {
	ids    []string
	total  int
	cursor string
}

// askPrefixPage sends req to the handler of verb, prefix or prefixIDs.
func askPrefixPage(ctx context.Context, c *Component, verb string, req graph.PrefixQueryRequest) (prefixPage, error) {
	data, err := json.Marshal(req)
	if err != nil {
		return prefixPage{}, err
	}
	handler := c.handleQueryPrefixWithMaxPayload
	if verb == "prefixIDs" {
		handler = c.handleQueryPrefixIDsWithMaxPayload
	}
	reply, err := handler(ctx, data, 1<<20)
	if err != nil {
		return prefixPage{}, err
	}
	return decodePrefixPage(reply)
}

// decodePrefixPage reads a reply of either prefix verb.
func decodePrefixPage(reply []byte) (prefixPage, error) {
	var page struct {
		Entities   []struct{ ID string } `json:"entities"`
		IDs        []string              `json:"ids"`
		Total      int                   `json:"total"`
		NextCursor string                `json:"next_cursor"`
	}
	if err := json.Unmarshal(reply, &page); err != nil {
		return prefixPage{}, err
	}
	for _, entity := range page.Entities {
		page.IDs = append(page.IDs, entity.ID)
	}
	return prefixPage{ids: page.IDs, total: page.Total, cursor: page.NextCursor}, nil
}

func mustPrefixPage(t *testing.T, c *Component, verb string, req graph.PrefixQueryRequest) prefixPage {
	t.Helper()
	page, err := askPrefixPage(t.Context(), c, verb, req)
	if err != nil {
		t.Fatalf("%s page after cursor %q: %v", verb, req.Cursor, err)
	}
	return page
}

// listedKeys is what a bucket's listing gives for keys.
func listedKeys(keys []string) jetstream.KeyLister {
	ch := make(chan string, len(keys))
	for _, key := range keys {
		ch <- key
	}
	close(ch)
	return &mockKeyLister{ch: ch}
}

// spec: graph-transport-boundary / A continued prefix page is cut from the kept listing
//
// TestStaggeredVerbsListOnceEach: both verbs walk one prefix, and each asks for its next page while
// the other's page is still being answered. The test holds every listing and releases it, so the
// order is the same on every run. If the verbs shared one listing, one of them could not use what it
// listed once the other had started a later one, and in this order every page would list.
func TestStaggeredVerbsListOnceEach(t *testing.T) {
	const verbIDs, verbEntities = "prefixIDs", "prefix"
	c, bucket := createTestComponentWithMockKVBucket(t, withAuthority("acme", "ops"))
	var ids []string
	for i := range 12 {
		ids = append(ids, fmt.Sprintf("acme.ops.dom.sys.type.entity-%03d", i))
		storePrefixEntity(t, c, ids[i])
	}

	// Every listing announces itself and waits for the test.
	started := make(chan chan struct{})
	bucket.listFilteredFunc = func(context.Context, ...string) (jetstream.KeyLister, error) {
		release := make(chan struct{})
		started <- release
		<-release
		return listedKeys(ids), nil
	}

	type answer struct {
		page prefixPage
		err  error
	}
	type walk struct {
		cursor   string
		served   []string
		listings int
		release  chan struct{} // the listing the page waits for, nil when it needed none
		answered chan answer
	}
	walks := map[string]*walk{verbIDs: {}, verbEntities: {}}
	// begin asks for the walk's next page, and returns once it is listing or answered. Only one page
	// is begun at a time, so a listing that announces itself is that page's.
	begin := func(verb string) {
		w := walks[verb]
		w.answered = make(chan answer, 1)
		w.release = nil
		done := make(chan struct{})
		go func() {
			defer close(done)
			page, err := askPrefixPage(t.Context(), c, verb, graph.PrefixQueryRequest{Prefix: "acme", Limit: 2, Cursor: w.cursor})
			w.answered <- answer{page, err}
		}()
		select {
		case w.release = <-started:
			w.listings++
		case <-done:
		}
	}
	// finish lets the page's listing end, and takes its reply.
	finish := func(verb string) {
		w := walks[verb]
		if w.release != nil {
			close(w.release)
		}
		got := <-w.answered
		if got.err != nil {
			t.Fatalf("%s page after cursor %q: %v", verb, w.cursor, got.err)
		}
		w.served = append(w.served, got.page.ids...)
		w.cursor = got.page.cursor
	}

	begin(verbIDs)
	begin(verbEntities)
	for more := true; more; {
		more = false
		for _, verb := range []string{verbIDs, verbEntities} {
			finish(verb)
			if walks[verb].cursor != "" {
				begin(verb)
				more = true
			}
		}
	}
	for verb, w := range walks {
		if !slices.Equal(w.served, ids) {
			t.Errorf("%s served %v, want %v", verb, w.served, ids)
		}
		if w.listings != 1 {
			t.Errorf("%s listed the keys %d times in %d pages, want once", verb, w.listings, len(ids)/2)
		}
	}
}

// spec: graph-transport-boundary / A first prefix page always lists the keys
//
// TestVerbsDoNotShareAListing: prefixIDs starts listing, an entity is written, and prefix serves its
// first page, which shows it. Then the older listing ends and is kept. The later pages of prefix show
// the entity all the same.
func TestVerbsDoNotShareAListing(t *testing.T) {
	c, bucket := createTestComponentWithMockKVBucket(t, withAuthority("acme", "ops"))
	ids := []string{"acme.ops.dom.sys.type.a", "acme.ops.dom.sys.type.b", "acme.ops.dom.sys.type.c"}
	storePrefixEntity(t, c, ids[0])
	storePrefixEntity(t, c, ids[1])
	started, release := make(chan struct{}), make(chan struct{})
	var listings atomic.Int64
	bucket.listFilteredFunc = func(context.Context, ...string) (jetstream.KeyLister, error) {
		if listings.Add(1) > 1 {
			return listedKeys(ids), nil
		}
		close(started)
		<-release
		return listedKeys(ids[:2]), nil
	}

	older := make(chan error, 1)
	go func() {
		_, err := askPrefixPage(t.Context(), c, "prefixIDs", graph.PrefixQueryRequest{Prefix: "acme", Limit: 1})
		older <- err
	}()
	<-started
	storePrefixEntity(t, c, ids[2])
	req := graph.PrefixQueryRequest{Prefix: "acme", Limit: 1}
	page := mustPrefixPage(t, c, "prefix", req)
	served := page.ids
	close(release)
	if err := <-older; err != nil {
		t.Fatalf("prefixIDs: %v", err)
	}
	for page.cursor != "" {
		req.Cursor = page.cursor
		page = mustPrefixPage(t, c, "prefix", req)
		served = append(served, page.ids...)
	}
	if !slices.Equal(served, ids) {
		t.Errorf("prefix served %v, want %v", served, ids)
	}
}

// spec: graph-transport-boundary / A first prefix page always lists the keys
//
// TestFirstPageListsAgain: with a listing kept, a request without a cursor shows an entity written
// since, and so do the pages after it.
func TestFirstPageListsAgain(t *testing.T) {
	for _, verb := range []string{"prefix", "prefixIDs"} {
		t.Run(verb, func(t *testing.T) {
			c := createTestComponentWithMockKV(t, withAuthority("acme", "ops"))
			ids := []string{"acme.ops.dom.sys.type.a", "acme.ops.dom.sys.type.b", "acme.ops.dom.sys.type.c"}
			storePrefixEntity(t, c, ids[0])
			storePrefixEntity(t, c, ids[1])
			first := graph.PrefixQueryRequest{Prefix: "acme", Limit: 1}
			if page := mustPrefixPage(t, c, verb, first); page.total != 2 {
				t.Fatalf("total before the write = %d, want 2", page.total)
			}

			storePrefixEntity(t, c, ids[2])
			var served []string
			req := first
			for {
				page := mustPrefixPage(t, c, verb, req)
				if page.total != 3 {
					t.Errorf("total after the write = %d, want 3", page.total)
				}
				served = append(served, page.ids...)
				if req.Cursor = page.cursor; req.Cursor == "" {
					break
				}
			}
			if !slices.Equal(served, ids) {
				t.Errorf("served %v after the write, want %v", served, ids)
			}
		})
	}
}

// TestLaterPageOfAnotherFilter: one verb walks four selections of one store at once, by prefix, by
// pattern and with neither. Each walk serves its own entities, from one listing.
func TestLaterPageOfAnotherFilter(t *testing.T) {
	c, bucket := createTestComponentWithMockKVBucket(t, withAuthority("acme", "ops"))
	var ids []string
	for _, kind := range []string{"car", "drone", "truck"} {
		for i := range 4 {
			ids = append(ids, fmt.Sprintf("acme.ops.dom.sys.%s.%d", kind, i))
			storePrefixEntity(t, c, ids[len(ids)-1])
		}
	}
	listings := map[string]int{}
	bucket.listFilteredFunc = func(_ context.Context, filters ...string) (jetstream.KeyLister, error) {
		listings[filters[0]]++
		return listedKeys(slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !matchesNATSFilters(id, filters) })), nil
	}

	walks := []struct {
		request graph.PrefixQueryRequest
		filter  string
		want    []string
		served  []string
	}{
		{request: graph.PrefixQueryRequest{}, filter: ">", want: ids},
		{request: graph.PrefixQueryRequest{Prefix: "acme.ops.dom.sys.car"}, filter: "acme.ops.dom.sys.car.>", want: ids[:4]},
		{request: graph.PrefixQueryRequest{Prefix: "acme.ops.dom.sys.drone"}, filter: "acme.ops.dom.sys.drone.>", want: ids[4:8]},
		{request: graph.PrefixQueryRequest{Pattern: "acme.ops.*.*.truck.*"}, filter: "acme.ops.*.*.truck.*", want: ids[8:]},
	}
	for round := range len(ids) {
		for i := range walks {
			walk := &walks[i]
			if round > 0 && walk.request.Cursor == "" {
				continue // at its end
			}
			walk.request.Limit = 1
			page := mustPrefixPage(t, c, "prefixIDs", walk.request)
			walk.served = append(walk.served, page.ids...)
			walk.request.Cursor = page.cursor
		}
	}
	for _, walk := range walks {
		if !slices.Equal(walk.served, walk.want) {
			t.Errorf("the walk of %q served %v, want %v", walk.filter, walk.served, walk.want)
		}
		if listings[walk.filter] != 1 {
			t.Errorf("the walk of %q listed the keys %d times, want once", walk.filter, listings[walk.filter])
		}
	}
}

// TestLaterPageUnderAnEndedContext: a page whose context has ended is refused with one error, whether
// its listing is kept or not, and a kept one stays in place.
func TestLaterPageUnderAnEndedContext(t *testing.T) {
	for _, verb := range []string{"prefix", "prefixIDs"} {
		t.Run(verb, func(t *testing.T) {
			c := createTestComponentWithMockKV(t, withAuthority("acme", "ops"))
			for _, name := range []string{"a", "b", "c"} {
				storePrefixEntity(t, c, "acme.ops.dom.sys.type."+name)
			}
			ended, cancel := context.WithCancel(t.Context())
			cancel()
			req := graph.PrefixQueryRequest{Prefix: "acme", Limit: 1, Cursor: cursorOf("acme.ops.dom.sys.type.a")}
			_, unkept := askPrefixPage(ended, c, verb, req)
			if !errors.Is(unkept, context.Canceled) {
				t.Fatalf("page under an ended context, no listing kept: %v, want context.Canceled", unkept)
			}
			mustPrefixPage(t, c, verb, graph.PrefixQueryRequest{Prefix: "acme", Limit: 1})
			page, err := askPrefixPage(ended, c, verb, req)
			if !errors.Is(err, context.Canceled) || err.Error() != unkept.Error() {
				t.Fatalf("page under an ended context = %+v, %v, want %v", page, err, unkept)
			}
			if page := mustPrefixPage(t, c, verb, req); !slices.Equal(page.ids, []string{"acme.ops.dom.sys.type.b"}) {
				t.Errorf("the page asked for again holds %v, want the second entity", page.ids)
			}
		})
	}
}

// spec: graph-transport-boundary / Kept listings have an age and a budget
//
// TestListingOverBudgetIsNotKept: a prefix whose keys count for more than the whole budget is paged,
// and each page lists the keys.
func TestListingOverBudgetIsNotKept(t *testing.T) {
	const (
		budget  = 64 << 20
		keySize = 256 // the longest entity ID
	)
	c, bucket := createTestComponentWithMockKVBucket(t, withAuthority("acme", "ops"))
	keys := make([]string, budget/(keySize+48)+1)
	for i := range keys {
		name := fmt.Sprintf("acme.ops.dom.sys.type.%07d", i)
		keys[i] = name + strings.Repeat("x", keySize-len(name))
	}
	var listings atomic.Int64
	bucket.listFilteredFunc = func(context.Context, ...string) (jetstream.KeyLister, error) {
		listings.Add(1)
		return listedKeys(keys), nil
	}

	const pages = 3
	req := graph.PrefixQueryRequest{Prefix: "acme", Limit: 2}
	var served []string
	for range pages {
		page := mustPrefixPage(t, c, "prefixIDs", req)
		if page.total != len(keys) {
			t.Fatalf("total = %d, want %d", page.total, len(keys))
		}
		served = append(served, page.ids...)
		req.Cursor = page.cursor
	}
	if want := keys[:2*pages]; !slices.Equal(served, want) {
		t.Errorf("served %v, want %v", served, want)
	}
	if got := listings.Load(); got != pages {
		t.Errorf("%d listings for %d pages, want one a page", got, pages)
	}
}
