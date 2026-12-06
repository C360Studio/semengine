package follower

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// ServeQueries subscribes handlers, keyed by verb name, to the subject of every verb graph.QueryVerbs declares for responder, in table
// order, and to no other subject. A declared verb with no handler is refused, naming the verb and its subject, before
// any subscription is made. Once every subject is subscribed it logs one "query handlers registered" record listing
// the subjects. A nil logger logs to slog.Default().
//
// When a subscription fails, ServeQueries returns that error together with every subscription it already made. The
// caller stores the result before it checks the error, so the cleanup of a failed Start drains them:
//
//	c.subscriptions, err = follower.ServeQueries(ctx, c.natsClient, c.logger, graph.ResponderGraphLexical, handlers)
func ServeQueries(
	ctx context.Context,
	client *natsclient.Client,
	logger *slog.Logger,
	responder string,
	handlers map[string]func(context.Context, []byte) ([]byte, error),
) ([]*natsclient.Subscription, error) {
	if client == nil {
		return nil, invalid("nil client")
	}
	return serveQueries(ctx, client.SubscribeForRequests, logger, responder, handlers)
}

// serveQueries is ServeQueries over subscribe, the client's SubscribeForRequests.
func serveQueries(
	ctx context.Context,
	subscribe func(context.Context, string, func(context.Context, []byte) ([]byte, error)) (*natsclient.Subscription, error),
	logger *slog.Logger,
	responder string,
	handlers map[string]func(context.Context, []byte) ([]byte, error),
) ([]*natsclient.Subscription, error) {
	if logger == nil {
		logger = slog.Default()
	}
	var verbs []graph.QueryVerb
	for _, verb := range graph.QueryVerbs() {
		if verb.Responder != responder {
			continue
		}
		if handlers[verb.Name] == nil {
			return nil, errs.WrapInvalid(
				fmt.Errorf("query verb %q (%s) is declared for %s but has no handler", verb.Name, verb.Subject, responder),
				"follower", "ServeQueries", "match handlers")
		}
		verbs = append(verbs, verb)
	}
	subscriptions := make([]*natsclient.Subscription, 0, len(verbs))
	subjects := make([]string, 0, len(verbs))
	for _, verb := range verbs {
		sub, err := subscribe(ctx, verb.Subject, handlers[verb.Name])
		if err != nil {
			return subscriptions, errs.Wrap(err, "follower", "ServeQueries", "subscribe "+verb.Name+" query")
		}
		subscriptions = append(subscriptions, sub)
		subjects = append(subjects, verb.Subject)
	}
	logger.Info("query handlers registered", slog.Any("subjects", subjects))
	return subscriptions, nil
}
