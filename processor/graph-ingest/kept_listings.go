package graphingest

import (
	"sync"
	"time"
)

const (
	// keptListingAge is how long a listing is used, counted from its start.
	keptListingAge = time.Minute
	// keptListingsBudget is what all kept listings together may count for. It is an estimate of
	// their memory, not a cap on the heap.
	keptListingsBudget = 64 << 20
	// keptKeyOverhead is what a key counts for beside its length: its string header, and what the
	// allocator and the subject it was cut from add.
	keptKeyOverhead = 48
)

// listingPair is what a listing is kept for: the verb that asked, and the filter sent to NATS.
type listingPair struct{ verb, filter string }

// keptListings holds the sorted keys of the latest listing of each verb and filter, so that the
// pages after the first are cut from them instead of listing the keys again. The zero value is ready
// for use.
//
// The caller asks lookup first, lists when it gives nothing, and hands what it listed to keep. No
// page is then cut from a listing older than its caller's first page. That relies on each verb being
// served one request at a time, which natsclient promises for one subscription: listings of one pair
// never overlap, so the one kept is the last one started, and it started after the first page of
// every caller that can use it. Serving a verb's requests side by side breaks this.
//
// The keys are shared by every page cut from them: read them, never sort, change or append to them.
//
// mu is needed because the two verbs and the status loop run side by side. It is never held while
// keys are listed.
type keptListings struct {
	mu     sync.Mutex
	byPair map[listingPair]keptListing
}

type keptListing struct {
	keys    []string
	started time.Time
	size    int // what the keys count for against keptListingsBudget
}

func (l keptListing) expired(now time.Time) bool { return now.Sub(l.started) >= keptListingAge }

// lookup returns the keys a page of pair is cut from, or false when the caller has to list them. A
// first page always has to, and drops the listing kept for pair: it is older than that page, so no
// later page may use it, even when the new one fails or cannot be kept.
func (k *keptListings) lookup(pair listingPair, firstPage bool, now time.Time) ([]string, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if firstPage {
		delete(k.byPair, pair)
		return nil, false
	}
	kept, ok := k.byPair[pair]
	if !ok || kept.expired(now) {
		return nil, false
	}
	return kept.keys, true
}

// keep holds keys, sorted and each once, as the listing of pair that began at started. It drops the
// oldest others when they do not fit together. A listing over the budget by itself is not kept, nor is
// one of fewer than two keys, which has no second page.
func (k *keptListings) keep(pair listingPair, keys []string, started time.Time) {
	size := 0
	for _, key := range keys {
		size += len(key) + keptKeyOverhead
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.byPair, pair)
	if len(keys) < 2 || size > keptListingsBudget {
		return
	}
	total := size
	for _, kept := range k.byPair {
		total += kept.size
	}
	// shortcut: each listing dropped scans all that are kept, with mu held; sort them once by their start
	// when thousands of small listings are kept at a time.
	for total > keptListingsBudget {
		var oldest listingPair
		var found bool
		for other, kept := range k.byPair {
			if !found || kept.started.Before(k.byPair[oldest].started) {
				oldest, found = other, true
			}
		}
		total -= k.byPair[oldest].size
		delete(k.byPair, oldest)
	}
	if k.byPair == nil {
		k.byPair = map[listingPair]keptListing{}
	}
	k.byPair[pair] = keptListing{keys: keys, started: started, size: size}
}

// dropExpired frees the listings no page may use any more.
func (k *keptListings) dropExpired(now time.Time) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for pair, kept := range k.byPair {
		if kept.expired(now) {
			delete(k.byPair, pair)
		}
	}
}

// clear frees every listing.
func (k *keptListings) clear() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.byPair = nil
}
