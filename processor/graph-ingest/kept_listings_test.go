package graphingest

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"pgregory.net/rapid"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/readiness"
)

// Requirements: graph-transport-boundary/A continued prefix page is cut from the kept listing,
// graph-transport-boundary/A first prefix page always lists the keys, and
// graph-transport-boundary/Kept listings have an age and a budget
//
// A history is what four callers, two on each verb, do on two filters, with the two verbs' listings
// overlapping in any way and each verb serving one request at a time. After every step the kept
// listings are compared with a model written from the requirements. Two laws are checked beside the
// model, from the callers' side alone:
//
//   - freshness: no page is cut from a listing that started before its caller's first page;
//   - cost: when every listing has at least two keys, all fit together, none expires and none fails,
//     there are as many listings as first pages.
//
// Real clocks, NATS and the entities on a page are outside it; the integration tests have those.

// keptStep is one step of a history, taken after the clock has moved on by wait. A verb that is not
// listing takes a request: caller's next page, or its first one, on filter, when first is set or it
// has none yet. A verb that is listing ends that listing: with keys counting for size in total, or
// with an error when failed is set. With free set the step is the status loop's instead.
type keptStep struct {
	wait   time.Duration
	free   bool
	caller int // 0 and 1 ask on prefix, 2 and 3 on prefixIDs
	first  bool
	filter int
	size   int
	failed bool
}

const (
	modelAge    = time.Minute
	modelBudget = 64 << 20
	modelPerKey = 48
)

// bigKey is cut to the length a listing's size needs. Its bytes are shared, so a large listing costs
// the test no memory.
var bigKey = strings.Repeat("k", modelBudget+1)

// listingOfSize gives the keys of listing n: together they count for size, or for one key when size
// has no room for two. The first names the listing.
func listingOfSize(n, size int) []string {
	name := fmt.Sprintf("%08d", n)
	rest := size - len(name) - 2*modelPerKey
	if rest < 1 {
		return []string{name}
	}
	return []string{name, bigKey[:rest]}
}

// modelListing is one listing of a history.
type modelListing struct {
	pair    listingPair
	number  int
	started time.Time
	size    int
	keys    int
}

// checkKeptHistory runs steps against a keptListings and the model, and reports whether the cost law
// applied to the history.
func checkKeptHistory(ft failer, steps []keptStep) (costChecked bool) {
	ft.Helper()
	var (
		held     keptListings
		kept     []modelListing // the model: what may be used, oldest first, expired ones included
		now      = fixtureTime
		listings int
		firsts   int
		plain    = true // no listing expired, failed, was short or lost to the budget
	)
	type caller struct {
		walking   bool
		filter    int
		firstPage time.Time
	}
	callers := make([]caller, 4)
	inFlight := map[string]*modelListing{}

	drop := func(pair listingPair) {
		kept = slices.DeleteFunc(kept, func(l modelListing) bool { return l.pair == pair })
	}
	for i, step := range steps {
		now = now.Add(step.wait + time.Nanosecond) // no two steps at one instant
		if step.free {
			held.dropExpired(now)
			before := len(kept)
			kept = slices.DeleteFunc(kept, func(l modelListing) bool { return now.Sub(l.started) >= modelAge })
			plain = plain && len(kept) == before
			if len(held.byPair) != len(kept) {
				ft.Fatalf("step %d: %d listings held after the expired were freed, want %d", i, len(held.byPair), len(kept))
			}
			continue
		}
		verb := []string{"prefix", "prefixIDs"}[step.caller/2]

		if listing := inFlight[verb]; listing != nil {
			delete(inFlight, verb)
			if step.failed {
				plain = false
				continue
			}
			keys := listingOfSize(listing.number, step.size)
			listing.keys = len(keys)
			for _, key := range keys {
				listing.size += len(key) + modelPerKey
			}
			held.keep(listing.pair, keys, listing.started)

			drop(listing.pair)
			if listing.keys < 2 || listing.size > modelBudget {
				plain = false
				continue
			}
			kept = append(kept, *listing)
			slices.SortFunc(kept, func(a, b modelListing) int { return a.started.Compare(b.started) })
			for total := func() (sum int) {
				for _, l := range kept {
					sum += l.size
				}
				return sum
			}; total() > modelBudget; {
				plain = false
				oldest := slices.IndexFunc(kept, func(l modelListing) bool { return l.pair != listing.pair })
				kept = slices.Delete(kept, oldest, oldest+1)
			}
			counted := 0
			for _, l := range held.byPair {
				counted += l.size
			}
			if counted > modelBudget || len(held.byPair) != len(kept) {
				ft.Fatalf("step %d: %d listings held that count for %d, want %d within %d",
					i, len(held.byPair), counted, len(kept), modelBudget)
			}
			continue
		}

		c := &callers[step.caller]
		first := step.first || !c.walking
		if first {
			*c = caller{walking: true, filter: step.filter, firstPage: now}
			firsts++
		}
		pair := listingPair{verb: verb, filter: fmt.Sprintf("acme.f%d.>", c.filter)}
		keys, ok := held.lookup(pair, first, now)

		var want *modelListing
		if first {
			drop(pair)
		} else if at := slices.IndexFunc(kept, func(l modelListing) bool { return l.pair == pair }); at >= 0 {
			if now.Sub(kept[at].started) < modelAge {
				want = &kept[at]
			} else {
				plain = false
			}
		}
		if ok != (want != nil) {
			ft.Fatalf("step %d: a %s page (first: %v) was given a kept listing: %v, want %v", i, verb, first, ok, want != nil)
		}
		if ok {
			if want.started.Before(c.firstPage) {
				ft.Fatalf("step %d: listing %d started before the first page of the caller it serves", i, want.number)
			}
			if name := fmt.Sprintf("%08d", want.number); keys[0] != name || len(keys) != want.keys {
				ft.Fatalf("step %d: served listing %s with %d keys, want %s with %d", i, keys[0], len(keys), name, want.keys)
			}
			continue
		}
		listings++
		inFlight[verb] = &modelListing{pair: pair, number: listings, started: now}
	}
	if plain && listings != firsts {
		ft.Fatalf("%d listings for %d first pages, want one each", listings, firsts)
	}
	return plain
}

// TestKeptListings runs the named histories first, so that each part of the rule is reached on every
// run, then the generated ones.
func TestKeptListings(t *testing.T) {
	const (
		small = 1 << 10
		half  = modelBudget/2 + 1 // two do not fit together
		over  = modelBudget + 1
	)
	// A step of caller c: a first page on filter f, a later page, and the end of its verb's listing.
	first := func(c, f int) keptStep { return keptStep{caller: c, first: true, filter: f} }
	next := func(c int) keptStep { return keptStep{caller: c} }
	end := func(c, size int) keptStep { return keptStep{caller: c, size: size} }
	after := func(wait time.Duration, s keptStep) keptStep { s.wait = wait; return s }

	named := []struct {
		name  string
		steps []keptStep
		cost  bool // the cost law applies
	}{
		{"a walk", []keptStep{first(0, 0), end(0, small), next(0), next(0)}, true},
		{"both verbs walk one filter, their listings overlapping",
			[]keptStep{first(2, 0), first(0, 0), end(2, small), next(2), end(0, small), next(0), next(2), next(0)}, true},
		{"two walks of one verb on one filter",
			[]keptStep{first(0, 0), end(0, small), first(1, 0), end(1, small), next(0), next(1)}, true},
		{"a first page whose result is over the budget",
			[]keptStep{first(0, 0), end(0, small), first(1, 0), end(1, over), next(0), end(0, small), next(1)}, false},
		{"a first page whose listing fails",
			[]keptStep{first(0, 0), end(0, small), first(1, 0), {caller: 1, failed: true}, next(0), end(0, small), next(0)}, false},
		{"a listing of the whole budget is kept", []keptStep{first(0, 0), end(0, modelBudget), next(0)}, true},
		{"a listing of one key", []keptStep{first(0, 0), end(0, 1), next(0), end(0, 1)}, false},
		{"a listing used just before it expires",
			[]keptStep{first(0, 0), end(0, small), after(modelAge-3*time.Nanosecond, next(0))}, true},
		{"a listing that expired",
			[]keptStep{first(0, 0), end(0, small), after(modelAge-2*time.Nanosecond, next(0)), end(0, small), next(0)}, false},
		{"expired listings are freed, others are not",
			[]keptStep{first(0, 0), end(0, small), after(40*time.Second, first(2, 0)), end(2, small),
				{wait: 20 * time.Second, free: true}, next(2), next(0)}, false},
		{"the oldest is dropped for room",
			[]keptStep{first(0, 0), end(0, small), first(0, 1), end(0, half), first(2, 0), end(2, half), next(2), first(1, 0)}, false},
		{"the oldest is dropped for room, and one that fits stays",
			[]keptStep{first(0, 1), end(0, half), first(1, 0), end(1, small), first(2, 0), end(2, half), next(1), next(2), next(0)}, false},
	}
	for _, history := range named {
		t.Run(history.name, func(t *testing.T) {
			if got := checkKeptHistory(t, history.steps); got != history.cost {
				t.Fatalf("the cost law applied: %v, want %v", got, history.cost)
			}
		})
	}

	step := rapid.Custom(func(rt *rapid.T) keptStep {
		return keptStep{
			wait: rapid.SampledFrom([]time.Duration{0, 0, 0, time.Second, 25 * time.Second, modelAge}).Draw(rt, "wait"),
			free: rapid.IntRange(0, 9).Draw(rt, "free") == 0,

			caller: rapid.IntRange(0, 3).Draw(rt, "caller"),
			first:  rapid.IntRange(0, 4).Draw(rt, "first") == 0,
			filter: rapid.IntRange(0, 1).Draw(rt, "filter"),
			size:   rapid.SampledFrom([]int{small, small, small, 1, modelBudget / 3, half, over}).Draw(rt, "size"),
			failed: rapid.IntRange(0, 9).Draw(rt, "failed") == 0,
		}
	})
	// Half of the histories are plain, since a long mixed one never meets the cost law's condition.
	plainStep := rapid.Map(step, func(s keptStep) keptStep {
		s.wait, s.size, s.failed = 0, small, false
		return s
	})
	t.Run("generated", func(t *testing.T) {
		rapid.Check(t, func(rt *rapid.T) {
			// Drawn on its own, since a slice drawn between 1 and 60 has six steps on average.
			length := rapid.SampledFrom([]int{5, 15, 30, 60}).Draw(rt, "length")
			steps := rapid.SliceOfN(step, length, length)
			if rapid.Bool().Draw(rt, "plain") {
				steps = rapid.SliceOfN(plainStep, length, length)
			}
			checkKeptHistory(rt, steps.Draw(rt, "steps"))
		})
	})
}

// spec: graph-transport-boundary / Kept listings have an age and a budget
//
// TestExpiredListingIsFreed: the status loop frees a listing once a minute has passed since it
// started, with no request asking for it. The bubble's clock gives the listing a duration, so an age
// counted from its end would free it one tick later. Stop frees what is left.
func TestExpiredListingIsFreed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, bucket := createTestComponentWithMockKVBucket(t, withAuthority("acme", "ops"))
		var err error
		c.statusPublisher, err = readiness.NewPublisher(&recordingStatusWriter{}, readiness.KeyGraphIngest)
		if err != nil {
			t.Fatal(err)
		}
		bucket.listFilteredFunc = func(context.Context, ...string) (jetstream.KeyLister, error) {
			<-time.After(2 * time.Second)
			return listedKeys([]string{"acme.ops.dom.sys.type.a", "acme.ops.dom.sys.type.b"}), nil
		}
		held := func() int {
			c.listings.mu.Lock()
			defer c.listings.mu.Unlock()
			return len(c.listings.byPair)
		}

		start := time.Now()
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			c.statusMetricsLoop(ctx)
		}()
		req := graph.PrefixQueryRequest{Prefix: "acme", Limit: 1}
		mustPrefixPage(t, c, "prefixIDs", req)

		for _, at := range []struct {
			after time.Duration
			held  int
		}{{59 * time.Second, 1}, {60 * time.Second, 0}} {
			<-time.After(time.Until(start.Add(at.after)))
			synctest.Wait() // the tick of this instant, if there is one, has been handled
			if got := held(); got != at.held {
				t.Errorf("%d listings held %s after the listing started, want %d", got, at.after, at.held)
			}
		}

		mustPrefixPage(t, c, "prefixIDs", req)
		if got := held(); got != 1 {
			t.Fatalf("%d listings held after another first page, want 1", got)
		}
		cancel()
		<-done
		c.clearLifecycleHandles()
		if got := held(); got != 0 {
			t.Errorf("%d listings held after Stop's release, want none", got)
		}
	})
}
