package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/c360studio/semengine/internal/lifecycleguard"
	"github.com/c360studio/semengine/internal/maxdelivery"
	"github.com/c360studio/semengine/pkg/errs"
)

// maxDeliveryObserverServiceName is the name RegisterAll gives the max-delivery observer.
const maxDeliveryObserverServiceName = "max-delivery-observer"

// maxDeliveryObserverConfig is the observer's configuration, which defines no key.
type maxDeliveryObserverConfig struct{}

// MaxDeliveryObserverService counts and logs each message a JetStream consumer gives up on: it
// binds the durable semengine-max-delivery-observer on MAX_DELIVERY_EVENTS, which EnsureStreams
// creates, and counts every max-deliver notice on
// semengine_nats_max_delivery_exhaustions_total{domain,stream,consumer} and in an error-level log
// record (internal/maxdelivery's README says what is counted and what the observer needs).
// ResolveServiceConfigs turns it on in every configuration that does not turn it off.
type MaxDeliveryObserverService struct {
	*BaseService

	observer *maxdelivery.Observer
	logger   *slog.Logger

	// lifecycle admits one Start and makes Stop the only stop, over the base service and the
	// observer together, so a failed Start releases both (ADR-113).
	lifecycle lifecycleguard.Guard
}

// NewMaxDeliveryObserverService builds the max-delivery observer. Its configuration defines no
// key: any key is refused, naming it, and so is a key in another letter case. It refuses, as
// invalid data and naming the input, nil dependencies and a nil NATS client. A nil metrics
// registry is accepted: the counters are then registered nowhere and the log records are the only
// signal. It does no I/O: the stream and the durable are first reached at Start.
func NewMaxDeliveryObserverService(rawConfig json.RawMessage, deps *Dependencies) (Service, error) {
	if deps == nil {
		return nil, refuseMaxDeliveryObserver(errors.New("max-delivery-observer requires dependencies"),
			"check dependencies")
	}
	var cfg maxDeliveryObserverConfig
	if err := decodeStrictServiceJSON(rawConfig, &cfg); err != nil {
		return nil, refuseMaxDeliveryObserver(err, "parse max-delivery-observer config")
	}

	logger := slog.Default().With("service", maxDeliveryObserverServiceName)
	if deps.Logger != nil {
		logger = deps.Logger.With("service", maxDeliveryObserverServiceName)
	}
	// maxdelivery.New refuses a nil NATS client as invalid input, naming it.
	observer, err := maxdelivery.New(deps.NATSClient, deps.MetricsRegistry, logger)
	if err != nil {
		return nil, fmt.Errorf("build max-delivery observer: %w", err)
	}

	return &MaxDeliveryObserverService{
		BaseService: NewBaseServiceWithOptions(maxDeliveryObserverServiceName,
			WithLogger(deps.Logger), WithMetrics(deps.MetricsRegistry)),
		observer: observer,
		logger:   logger,
	}, nil
}

func refuseMaxDeliveryObserver(err error, action string) error {
	return errs.WrapInvalid(err, "MaxDeliveryObserverService", "NewMaxDeliveryObserverService", action)
}

// Start binds the durable and starts the base service. It fails, holding nothing, when the
// observer cannot start: when MAX_DELIVERY_EVENTS stays missing (an error matching
// natsclient.ErrStreamNotVisible), when the client is not connected or is closed, or when the
// server refuses the consumer. A process composed with this service therefore does not boot
// without its parked-message signal. It refuses a nil or ended context, a second Start and a Start
// after any Stop (errs.ErrAlreadyStarted); a refused Start holds nothing. ctx bounds Start only;
// ending it after Start returned stops nothing.
func (s *MaxDeliveryObserverService) Start(ctx context.Context) error {
	return s.lifecycle.Start(ctx, s.start, s.cleanup)
}

// start is Start's work, run by the lifecycle guard; a failure is rolled back through cleanup.
func (s *MaxDeliveryObserverService) start(ctx context.Context) error {
	if err := s.observer.Start(ctx); err != nil {
		return err
	}
	if err := s.BaseService.Start(ctx); err != nil {
		return err
	}
	s.logger.Info("max-delivery observer started")
	return nil
}

// Stop ends the observer's delivery, waits for its handlers to return, and stops the base
// service. It keeps the durable and what it has acknowledged. It returns nil only once both are
// done; if ctx ends first it returns that context's error and the next Stop waits again. A Stop
// after one that returned nil returns nil; a Stop while another runs is refused as transient.
func (s *MaxDeliveryObserverService) Stop(ctx context.Context) error {
	return s.lifecycle.Stop(ctx)
}

// cleanup is the one cleanup the lifecycle guard runs for a failed Start and for every Stop. Both
// stops can run again, so a Stop after one whose context ended finishes the job.
func (s *MaxDeliveryObserverService) cleanup(ctx context.Context) error {
	var observerErr error
	if err := s.observer.Stop(ctx); err != nil {
		observerErr = fmt.Errorf("stop max-delivery observer: %w", err)
	}
	var baseErr error
	if err := s.BaseService.Stop(ctx); err != nil {
		baseErr = fmt.Errorf("stop max-delivery observer base service: %w", err)
	}
	if err := errors.Join(observerErr, baseErr); err != nil {
		return err
	}
	s.logger.Info("max-delivery observer stopped")
	return nil
}
