package graphindextemporal

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync/atomic"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/follower"
	"github.com/c360studio/semengine/graph/readiness"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// key names graph-index-temporal once: its registration, its logger and its GRAPH_STATUS key,
// which is also the responder its range verb names (graph.ResponderGraphIndexTemporal).
const key = readiness.KeyGraphIndexTemporal

var _ component.Discoverable = (*Component)(nil)

// Component implements the graph-index-temporal processor.
type Component struct {
	config Config
	inputs []component.Port

	natsClient      *natsclient.Client
	logger          *slog.Logger
	metricsRegistry *metric.MetricsRegistry
	metrics         *temporalMetrics

	// lifecycle is the lifecycle state, Health and DataFlow (component.Lifecycle, ADR-108).
	lifecycle component.Lifecycle

	// start sets the follower and the index before the follower's Run begins.
	follower atomic.Pointer[follower.Follower] // read by Health at any time
	idx      *index

	// The handles start records for cleanup, which clears them once it has released them all.
	// runCancel ends the one run context (ADR-113) the follower's Run runs under; stopped closes
	// once Run has returned.
	runCancel context.CancelFunc
	stopped   chan struct{}
	// subscriptions are the query request subscriptions: one, for range, the only verb the table in
	// graph declares for graph-index-temporal.
	subscriptions []*natsclient.Subscription
}

// DeclarePorts is the component.PortDeclarer for graph-index-temporal: the ports
// CreateGraphIndexTemporal will report for rawConfig, computed without dependencies.
func DeclarePorts(rawConfig json.RawMessage, _ string) (component.PortConfig, error) {
	_, inputs, err := resolveConfig(rawConfig)
	if err != nil {
		return component.PortConfig{}, err
	}
	return component.PortConfigFrom(inputs, nil), nil
}

// resolveConfig decodes rawConfig, applies defaults, validates, and resolves the input ports. It
// is the one derivation DeclarePorts and CreateGraphIndexTemporal share. Validate refused every
// declared output, so there are none to resolve.
func resolveConfig(rawConfig json.RawMessage) (Config, []component.Port, error) {
	config, err := decodeConfig(rawConfig)
	if err != nil {
		return Config{}, nil, err
	}
	config.ApplyDefaults()
	if err := config.Validate(); err != nil {
		return Config{}, nil, errs.Wrap(err, "CreateGraphIndexTemporal", "factory", "config validation")
	}
	inputs := make([]component.Port, 0, len(config.Ports.Inputs))
	for _, definition := range config.Ports.Inputs {
		port, err := definition.Resolve(component.DirectionInput)
		if err != nil {
			return Config{}, nil, errs.WrapInvalid(err, "CreateGraphIndexTemporal", "factory", "resolve input port")
		}
		inputs = append(inputs, port)
	}
	return config, inputs, nil
}

// CreateGraphIndexTemporal is the factory function for graph-index-temporal components. It opens no
// connection.
func CreateGraphIndexTemporal(rawConfig json.RawMessage, deps component.Dependencies) (component.Discoverable, error) {
	if deps.NATSClient == nil {
		return nil, errs.WrapInvalid(errs.ErrInvalidConfig, "CreateGraphIndexTemporal", "factory", "NATSClient required")
	}
	config, inputs, err := resolveConfig(rawConfig)
	if err != nil {
		return nil, err
	}
	metrics, err := newTemporalMetrics(deps.MetricsRegistry)
	if err != nil {
		return nil, errs.Wrap(err, "CreateGraphIndexTemporal", "factory", "register metrics")
	}
	return &Component{
		config:          config,
		inputs:          inputs,
		natsClient:      deps.NATSClient,
		logger:          deps.GetLoggerWithComponent(key),
		metricsRegistry: deps.MetricsRegistry,
		metrics:         metrics,
	}, nil
}

// Register registers the graph-index-temporal factory with the component registry. It asks boot
// for no model registry: the temporal index needs no provider at any tier.
func Register(registry *component.Registry) error {
	return registry.Register(component.Registration{
		Name:        key,
		Type:        "processor",
		Protocol:    "nats",
		Domain:      "graph",
		Description: "In-memory temporal index over entity times, rebuilt from ENTITY_STATES on every start",
		Version:     "1.0.0",
		Schema:      schema,
		Factory:     CreateGraphIndexTemporal,
		Ports:       DeclarePorts,
	})
}

// InputPorts returns the input ports, fixed at construction.
func (c *Component) InputPorts() []component.Port { return slices.Clone(c.inputs) }

// OutputPorts returns no ports: the index lives in the component's memory.
func (c *Component) OutputPorts() []component.Port { return nil }

// Health reports the shell's verdict (component.Lifecycle.Health) over the follower's stuck
// states: a damaged entity, a failed status read or a lost feed. An unusable time is not
// stuck: it is the entity's own data, counted in every reply.
func (c *Component) Health() component.HealthStatus {
	var stuck []string
	if f := c.follower.Load(); f != nil {
		stuck = f.Stuck()
	}
	return c.lifecycle.Health(stuck...)
}

// DataFlow reports input messages: one per delivered ENTITY_STATES entry, update or delete, with
// the delivered value's length.
func (c *Component) DataFlow() component.FlowMetrics { return c.lifecycle.DataFlow() }

// Initialize marks the component initialized (no I/O); the factory validated the configuration.
func (c *Component) Initialize() error { return c.lifecycle.Initialize() }

// Start begins following ENTITY_STATES into a new, empty index, so every start rebuilds it. The
// lifecycle state is the shell's (component.Lifecycle): Start before Initialize, a nil or ended
// context and a second Start are refused, the second with errs.ErrAlreadyStarted, and a Start that
// fails is rolled back through cleanup. A component with no NATS client is refused first.
//
// ctx bounds Start only: the wait for ENTITY_STATES and the query subscriptions run under it. The
// follower's watch runs under a run context start creates and cleanup ends, so ending ctx after
// Start returned stops nothing (ADR-113). The range verb is served from Start until Stop.
func (c *Component) Start(ctx context.Context) error {
	if c.natsClient == nil {
		return errs.WrapFatal(errs.ErrNoConnection, "Component", "Start", "NATS client is required")
	}
	return c.lifecycle.Start(ctx, c.start, c.cleanup)
}

// start opens the follower and builds the index, starts what Stop joins, then subscribes to the
// range verb. Nothing it acquires before the run context needs releasing.
func (c *Component) start(ctx context.Context) error {
	f, err := follower.Open(ctx, follower.Config{
		Client:          c.natsClient,
		Key:             key,
		MetricsRegistry: c.metricsRegistry,
		Logger:          c.logger,
		StartupAttempts: c.config.StartupAttempts,
		StartupInterval: time.Duration(c.config.StartupInterval) * time.Millisecond,
		Deliver:         c.deliver,
		// Applying a value writes nothing that can fail: a value that does not decode is reported
		// damaged, and an unusable time is counted in each reply.
		Failed: func() (int64, map[string]uint64) { return 0, nil },
	})
	if err != nil {
		return errs.Wrap(err, "Component", "Start", "open the ENTITY_STATES follower")
	}
	// A Start context that ended during setup fails Start here, before anything is held
	// (ADR-113).
	if err := ctx.Err(); err != nil {
		return errs.Wrap(err, "Component", "Start", "context ended during startup")
	}
	c.idx = newIndex(c.metrics)
	c.follower.Store(f)

	// The one run context: Start's values without its cancellation, ended only by cleanup.
	runCtx, runCancel := context.WithCancel(context.WithoutCancel(ctx))
	c.runCancel = runCancel
	stopped := make(chan struct{})
	c.stopped = stopped
	go func() {
		defer close(stopped)
		if err := f.Run(runCtx); err != nil {
			c.logger.Warn("ENTITY_STATES watch did not stop cleanly", slog.Any("error", err))
		}
	}()
	// Last, so a request is served only once everything a handler reads is set; a failed
	// subscription is the last step that can fail, and its rollback drains those made, so they
	// are stored before the error is checked.
	c.subscriptions, err = follower.ServeQueries(ctx, c.natsClient, c.logger, graph.ResponderGraphIndexTemporal, c.queryHandlers())
	return err
}

// deliver is the follower's Deliver, on its Run goroutine. It does no I/O: the index applies the
// entry and the revision is completed. A value that is not a canonical entity state is damaged:
// it is reported to the follower first, so a reply that misses the entity already counts it, and
// then the entity leaves the index and its revision is completed unread. A valid write or a delete
// of the key clears it.
func (c *Component) deliver(_ context.Context, e follower.Entry) {
	c.lifecycle.CountInput(e.Bytes)
	f := c.follower.Load()
	if err := c.idx.apply(e); err != nil {
		if f.ReportDamaged(e.Key, e.Revision, err) {
			c.lifecycle.CountError()
			c.logger.Error("entity state refused; left out of the temporal index until a valid write or a delete",
				slog.String("entity", e.Key), slog.Uint64("revision", e.Revision), slog.Any("error", err))
		}
		c.idx.removeDamaged(e.Key, e.Revision)
		f.CompleteUnread(e.Key, e.Revision)
		return
	}
	f.Complete(e.Key, e.Revision)
}

// Stop stops the component through the shell, which runs cleanup: Stop before Start does nothing,
// and any non-nil Stop on a started component starts every teardown step, waits for them only as
// long as its context allows, and keeps what has not finished for the next Stop.
func (c *Component) Stop(ctx context.Context) error { return c.lifecycle.Stop(ctx) }

// cleanup releases what start acquired, for a Stop or a failed Start's rollback, tolerating a
// partial start. It starts every query subscription's drain and ends the run context whatever ctx
// says, so the follower stops even when ctx has already ended, then waits up to ctx for it to
// return. A query in flight returns soon after its bound: its scan stops early, and what follows
// the scan waits on nothing but the index's lock and the follower's damage record. A ctx that
// ends before everything has returned gives its error with the handles kept, and the next Stop
// resumes.
func (c *Component) cleanup(ctx context.Context) error {
	// Drain returns once every running handler has returned.
	var cleanupErr error
	for _, sub := range c.subscriptions {
		cleanupErr = errors.Join(cleanupErr, sub.Drain(ctx))
	}
	if c.runCancel != nil {
		c.runCancel()
	}
	if c.stopped != nil {
		select {
		case <-c.stopped:
		case <-ctx.Done():
		}
	}
	if err := errors.Join(cleanupErr, ctx.Err()); err != nil {
		return err
	}
	c.runCancel, c.stopped, c.subscriptions = nil, nil, nil
	return nil
}
