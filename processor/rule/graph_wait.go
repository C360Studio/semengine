package rule

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"slices"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/resource"
	"github.com/c360studio/semengine/pkg/errs"
)

const (
	// graphProbeEntity is the entity Start asks graph-ingest for to learn
	// whether it answers: a valid entity ID that no product stores, so the
	// usual answer is that there is no such entity.
	graphProbeEntity = "semengine.rule.start.probe.entity.none"
	// graphProbeInterval is the pause between two such requests.
	graphProbeInterval = 100 * time.Millisecond
	// defaultStartupAttempts and defaultStartupInterval are the wait of a pack
	// whose configuration gives no startup_attempts or startup_interval_ms,
	// or 0.
	defaultStartupAttempts = 30
	defaultStartupInterval = 500 * time.Millisecond
)

// awaitGraphIngest returns once graph-ingest answers requests, when an enabled
// rule of the live set can write the graph; otherwise it sends nothing. An
// action whose write fails counts as done and is not run again, and a write waits
// only as long as retry allows, so a rule that fired before graph-ingest answers
// could lose its write.
//
// It stops asking after retry's limit without an answer, and then counts the
// start (processorMetrics.unansweredStarts), logs one Warn and returns nil: a
// program without graph-ingest still starts, and retry does not wait again until
// graph-ingest has replied to a request. A ctx that ends first is returned,
// classified transient. Neither ends a request that waits behind a write the
// server is not reading, so the wait can last longer (ADR-112).
//
// The live set is read once, here: for a rule that first makes the pack write the
// graph, applied after this while graph-ingest does not answer, retry waits when
// the rule writes.
func (p *Processor) awaitGraphIngest(ctx context.Context, retry *graphRetry) error {
	if !p.set.Load().canWriteGraph(p.handlers.tripleWrites) {
		return nil
	}
	reader, err := graph.NewExactEntityReader(p.client, 0)
	if err != nil {
		return errs.Wrap(err, processorName, "Start", "graph-ingest reader")
	}
	limit := retry.limit
	began := time.Now()
	waitCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	// The limit ends the wait, not a number of attempts: a request that gets
	// no reply takes as long as its own timeout.
	watcher := resource.NewWatcher("graph-ingest", func(ctx context.Context) error {
		if _, err := reader.ReadExactEntity(ctx, graphProbeEntity); !graphIngestAnswered(err) {
			return err
		}
		return nil
	}, resource.Config{StartupAttempts: math.MaxInt, StartupInterval: graphProbeInterval})
	err = watcher.WaitForStartup(waitCtx)
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return errs.WrapTransient(err, processorName, "Start", "wait for graph-ingest to answer")
	}
	retry.giveUp()
	p.metrics.unansweredStarts.WithLabelValues(p.packID).Inc()
	slog.Default().WarnContext(ctx, "rule processor: graph-ingest does not answer; the rules start without it, and "+
		"until it answers each graph write of a rule fails and is not run again",
		slog.String("pack_id", p.packID),
		slog.Duration("waited", time.Since(began)),
		slog.Duration("limit", limit),
		slog.String("error", err.Error()))
	return nil
}

// graphIngestWait is how long Start goes on asking graph-ingest: attempts times
// interval, each taking its default when 0, and never more than a Duration
// holds.
func graphIngestWait(attempts int, interval time.Duration) time.Duration {
	if attempts == 0 {
		attempts = defaultStartupAttempts
	}
	if interval == 0 {
		interval = defaultStartupInterval
	}
	return min(time.Duration(attempts), math.MaxInt64/interval) * interval
}

// graphIngestAnswered reports whether err, from an exact read, shows that
// graph-ingest answers requests. Only a refusal in a reply is a
// ClassifiedError, as natsclient returns a request that got no reply as the
// transport's own error. A transient refusal is what graph-ingest sends until
// its start has completed.
func graphIngestAnswered(err error) bool {
	var refusal *errs.ClassifiedError
	return err == nil || errors.As(err, &refusal) && refusal.Class != errs.ErrorTransient
}

// canWriteGraph reports whether an enabled rule of the set can write the
// graph, for a pack whose graph integration is tripleWrites. A triple,
// reconcile or workflow action can. With graph integration on so can a
// product's action type, and any action with a firing cap: its first skip at
// the cap adds a vocabulary.RuleActionCapped statement whatever the action's
// type. No cap binds in a cron rule.
func (s *ruleSet) canWriteGraph(tripleWrites bool) bool {
	for _, r := range slices.Concat(s.messageRules, s.entityRules, s.cronRules) {
		for _, a := range slices.Concat(r.onEnter, r.onExit, r.whileTrue, r.onRecovery, r.actions, r.onDeadline) {
			_, builtin := builtinBodyKeys[a.Type]
			writes := builtin && a.Type != ActionTypePublish && a.Type != ActionTypeUpdateKV
			capped := r.def.Type != ruleTypeCron && (a.MaxIterations == nil || *a.MaxIterations > 0)
			if writes || tripleWrites && (!builtin || capped) {
				return true
			}
		}
	}
	return false
}
