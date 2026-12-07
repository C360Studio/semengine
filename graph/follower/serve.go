package follower

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// ServeQueries subscribes handlers, keyed by verb name, to the subject of every verb graph.QueryVerbs declares for responder, in table
// order, and to no other subject. Before any subscription is made it refuses, class invalid, a responder no verb names,
// a handler name that is not one of the responder's verbs, and a declared verb with no handler, naming each; when
// several handler names are not the responder's verbs, which one is named is unspecified. Once every subject is
// subscribed it logs one "query handlers registered" record listing the subjects. A nil logger logs to slog.Default().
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
	if len(verbs) == 0 {
		return nil, errs.WrapInvalid(fmt.Errorf("no query verb is declared for responder %q", responder),
			"follower", "ServeQueries", "match handlers")
	}
	for name := range handlers {
		if !slices.ContainsFunc(verbs, func(verb graph.QueryVerb) bool { return verb.Name == name }) {
			return nil, errs.WrapInvalid(fmt.Errorf("handler %q is not a query verb of %s", name, responder),
				"follower", "ServeQueries", "match handlers")
		}
	}
	subscriptions := make([]*natsclient.Subscription, 0, len(verbs))
	subjects := make([]string, 0, len(verbs))
	for _, verb := range verbs {
		sub, err := client.SubscribeForRequests(ctx, verb.Subject, handlers[verb.Name])
		if err != nil {
			return subscriptions, errs.Wrap(err, "follower", "ServeQueries", "subscribe "+verb.Name+" query")
		}
		subscriptions = append(subscriptions, sub)
		subjects = append(subjects, verb.Subject)
	}
	logger.Info("query handlers registered", slog.Any("subjects", subjects))
	return subscriptions, nil
}
