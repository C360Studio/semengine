package follower

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
)

// TestServeQueriesReturnsSubscriptionsMadeBeforeAFailure: when a subscribe fails part way, serveQueries returns that
// error together with every subscription already made and attempts no later subject, so a failed Start's cleanup
// drains what was made.
func TestServeQueriesReturnsSubscriptionsMadeBeforeAFailure(t *testing.T) {
	var subjects []string
	for _, verb := range graph.QueryVerbs() {
		if verb.Responder == graph.ResponderGraphIndex {
			subjects = append(subjects, verb.Subject)
		}
	}
	if len(subjects) < 3 {
		t.Fatalf("graph-index declares %d verbs; this test needs at least 3", len(subjects))
	}
	handlers := map[string]func(context.Context, []byte) ([]byte, error){}
	for _, verb := range graph.QueryVerbs() {
		if verb.Responder == graph.ResponderGraphIndex {
			handlers[verb.Name] = func(context.Context, []byte) ([]byte, error) { return nil, nil }
		}
	}

	refused := errors.New("subscribe refused")
	made := &natsclient.Subscription{}
	var attempted []string
	subscribe := func(_ context.Context, subject string, _ func(context.Context, []byte) ([]byte, error)) (*natsclient.Subscription, error) {
		attempted = append(attempted, subject)
		if len(attempted) == 2 {
			return nil, refused
		}
		return made, nil
	}

	subs, err := serveQueries(t.Context(), subscribe, slog.New(slog.DiscardHandler), graph.ResponderGraphIndex, handlers)
	if !errors.Is(err, refused) {
		t.Fatalf("serveQueries error = %v, want the subscribe failure", err)
	}
	if len(subs) != 1 || subs[0] != made {
		t.Fatalf("serveQueries returned %d subscriptions, want the one made before the failure", len(subs))
	}
	if len(attempted) != 2 || attempted[0] != subjects[0] || attempted[1] != subjects[1] {
		t.Fatalf("subscribed %v, want the first two declared subjects %v and nothing after the failure", attempted, subjects[:2])
	}
}
