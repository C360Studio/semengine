//go:build integration

package maxdelivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// The capture stream and the observer's durable, spelled here apart from the production code so
// a drift in either fails.
const (
	captureStream   = "MAX_DELIVERY_EVENTS"
	observerDurable = "semengine-max-delivery-observer"
)

// shared is this package's NATS server. It starts at the first reset; TestMain removes it after the tests.
var shared natsfixture.Shared

func TestMain(m *testing.M) { os.Exit(run(m)) }

func run(m *testing.M) int {
	code := m.Run()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := shared.Stop(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return code
}

// clientTimeout is the request timeout of the fixture client.
const clientTimeout = 15 * time.Second

// fixtureClient resets the package's shared server and returns a client connected to it.
func fixtureClient(t *testing.T) *natsclient.Client {
	t.Helper()
	return natsfixture.Open(t, shared.Reset(t), openClient)
}

func openClient(ctx context.Context, url string) (*natsclient.Client, func(context.Context) error, error) {
	client, err := natsclient.NewClient(url,
		natsclient.WithTimeout(clientTimeout),
		natsclient.WithMaxReconnects(0),
	)
	if err != nil {
		return nil, nil, err
	}
	if err := client.Connect(ctx); err != nil {
		return nil, nil, errors.Join(err, client.Close(ctx))
	}
	if err := client.WaitForConnection(ctx); err != nil {
		return nil, nil, errors.Join(err, client.Close(ctx))
	}
	return client, client.Close, nil
}

// ensureStreams creates the framework streams, MAX_DELIVERY_EVENTS among them, as a boot does
// before it starts the observer.
func ensureStreams(t *testing.T, client *natsclient.Client) {
	t.Helper()
	manager := config.NewStreamsManager(client, slog.New(slog.NewTextHandler(io.Discard, nil)))
	require.NoError(t, manager.EnsureStreams(t.Context(), &config.Config{}))
}

// startObserver builds and starts an observer on client and stops it when the test ends.
func startObserver(t *testing.T, client *natsclient.Client, registry *metric.MetricsRegistry, logger *slog.Logger) *Observer {
	t.Helper()
	observer, err := New(client, registry, logger)
	require.NoError(t, err)
	require.NoError(t, observer.Start(t.Context()))
	stopOnCleanup(t, observer)
	return observer
}

// stopOnCleanup stops observer when the test ends, under a fresh bounded context, since the
// test's own has ended by then. A Stop that already succeeded returns nil again.
func stopOnCleanup(t *testing.T, observer *Observer) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := observer.Stop(ctx); err != nil {
			t.Errorf("stop observer: %v", err)
		}
	})
}

// parkOne publishes one message to a new stream whose consumer, with the delivery limit a
// SemEngine JetStream input gets by default (3), refuses every delivery, so the server parks the
// message and publishes a max-deliver notice. It returns the message's stream sequence.
func parkOne(t *testing.T, client *natsclient.Client, stream, consumer string) uint64 {
	t.Helper()
	js, err := client.JetStream()
	require.NoError(t, err)
	subject := strings.ToLower(stream) + ".in"
	s, err := js.CreateStream(t.Context(), jetstream.StreamConfig{
		Name: stream, Subjects: []string{subject}, Storage: jetstream.MemoryStorage,
		Retention: jetstream.LimitsPolicy, Discard: jetstream.DiscardOld,
		MaxAge: time.Hour, MaxBytes: 1024 * 1024,
	})
	require.NoError(t, err)
	c, err := s.CreateOrUpdateConsumer(t.Context(), jetstream.ConsumerConfig{
		Durable: consumer, FilterSubject: subject, AckPolicy: jetstream.AckExplicitPolicy,
		DeliverPolicy: jetstream.DeliverAllPolicy, MaxDeliver: 3,
	})
	require.NoError(t, err)
	refusing, err := c.Consume(func(msg jetstream.Msg) { _ = msg.Nak() })
	require.NoError(t, err)
	t.Cleanup(refusing.Stop)

	ack, err := js.Publish(t.Context(), subject, []byte("park-me"))
	require.NoError(t, err)
	require.NotZero(t, ack.Sequence)
	return ack.Sequence
}

// storedNotice is the part of a notice in MAX_DELIVERY_EVENTS the tests check.
type storedNotice struct {
	Type           string `json:"type"`
	Stream         string `json:"stream"`
	Consumer       string `json:"consumer"`
	StreamSequence uint64 `json:"stream_seq"`
	Deliveries     uint64 `json:"deliveries"`
}

// awaitNoticeStored waits until MAX_DELIVERY_EVENTS holds the server's notice for stream and
// consumer, and returns it.
func awaitNoticeStored(t *testing.T, client *natsclient.Client, stream, consumer string) storedNotice {
	t.Helper()
	js, err := client.JetStream()
	require.NoError(t, err)
	subject := noticePrefix + "." + stream + "." + consumer
	notice, err := probe.Await(t.Context(), func(ctx context.Context) (storedNotice, error) {
		capture, err := js.Stream(ctx, captureStream)
		if err != nil {
			return storedNotice{}, err
		}
		raw, err := capture.GetLastMsgForSubject(ctx, subject)
		if err != nil {
			return storedNotice{}, err
		}
		var n storedNotice
		return n, json.Unmarshal(raw.Data, &n)
	}, func(n storedNotice) bool { return n.StreamSequence != 0 })
	require.NoError(t, err, "MAX_DELIVERY_EVENTS never held a notice on %s", subject)
	return notice
}

// awaitAllHandled waits until the observer's durable has acknowledged every event stored in
// MAX_DELIVERY_EVENTS, with nothing pending or awaiting acknowledgement, and returns its state.
// An observer counts and logs an event before it acknowledges it, so once this returns the
// counters and log records of every stored event are written.
func awaitAllHandled(t *testing.T, client *natsclient.Client) *jetstream.ConsumerInfo {
	t.Helper()
	js, err := client.JetStream()
	require.NoError(t, err)
	info, err := probe.Await(t.Context(), func(ctx context.Context) (*jetstream.ConsumerInfo, error) {
		capture, err := js.Stream(ctx, captureStream)
		if err != nil {
			return nil, err
		}
		streamInfo, err := capture.Info(ctx)
		if err != nil {
			return nil, err
		}
		if streamInfo.State.LastSeq == 0 {
			return nil, errors.New("MAX_DELIVERY_EVENTS holds nothing yet")
		}
		consumer, err := capture.Consumer(ctx, observerDurable)
		if err != nil {
			return nil, err
		}
		info, err := consumer.Info(ctx)
		if err != nil {
			return nil, err
		}
		if info.AckFloor.Stream < streamInfo.State.LastSeq {
			return info, fmt.Errorf("acknowledgement floor %d, last stored event %d",
				info.AckFloor.Stream, streamInfo.State.LastSeq)
		}
		return info, nil
	}, func(info *jetstream.ConsumerInfo) bool { return info.NumPending == 0 && info.NumAckPending == 0 })
	require.NoError(t, err, "the observer never acknowledged every stored notice")
	return info
}

func occurrenceLabels(stream, consumer string) map[string]string {
	// The shared server runs no JetStream domain.
	return map[string]string{"domain": "", "stream": stream, "consumer": consumer}
}

func TestParkedMessageIsRecordedAndCounted(t *testing.T) {
	client := fixtureClient(t)
	ensureStreams(t, client)
	registry := metric.NewMetricsRegistry()
	logger, logs := newRecordingLogger()
	startObserver(t, client, registry, logger)

	sequence := parkOne(t, client, "PARK_PROOF", "park-proof")

	notice := awaitNoticeStored(t, client, "PARK_PROOF", "park-proof")
	assert.Equal(t, "io.nats.jetstream.advisory.v1.max_deliver", notice.Type)
	assert.Equal(t, sequence, notice.StreamSequence)
	assert.Equal(t, uint64(3), notice.Deliveries)
	awaitAllHandled(t, client)
	// The acknowledgement awaited above follows the count and the log record.
	got, ok := counterValue(t, registry, exhaustionsName, occurrenceLabels("PARK_PROOF", "park-proof"))
	assert.True(t, ok, "no occurrence series for PARK_PROOF/park-proof")
	assert.Equal(t, 1.0, got)
	records := logs.withAttr("stream", "PARK_PROOF")
	require.Len(t, records, 1)
	assert.Equal(t, slog.LevelError, records[0].level)
	assert.Equal(t, fmt.Sprint(sequence), records[0].attrs["stream_sequence"].String())
	assert.Equal(t, "park-proof", records[0].attrs["consumer"].String())
}

func TestNoticeRetainedUntilObserverStarts(t *testing.T) {
	client := fixtureClient(t)
	ensureStreams(t, client)
	sequence := parkOne(t, client, "BEFORE_START", "before-start")
	awaitNoticeStored(t, client, "BEFORE_START", "before-start")

	registry := metric.NewMetricsRegistry()
	logger, logs := newRecordingLogger()
	startObserver(t, client, registry, logger)

	awaitAllHandled(t, client)
	// The acknowledgement awaited above follows the count and the log record.
	got, ok := counterValue(t, registry, exhaustionsName, occurrenceLabels("BEFORE_START", "before-start"))
	assert.True(t, ok, "no occurrence series for BEFORE_START/before-start")
	assert.Equal(t, 1.0, got)
	records := logs.withAttr("stream", "BEFORE_START")
	require.Len(t, records, 1)
	assert.Equal(t, fmt.Sprint(sequence), records[0].attrs["stream_sequence"].String())
}

func TestObserverDeliveryIsUnlimitedAndStopKeepsTheDurable(t *testing.T) {
	client := fixtureClient(t)
	ensureStreams(t, client)
	logger, _ := newRecordingLogger()
	observer, err := New(client, metric.NewMetricsRegistry(), logger)
	require.NoError(t, err)
	require.NoError(t, observer.Start(t.Context()))

	require.NoError(t, observer.Stop(t.Context()))
	require.NoError(t, observer.Stop(t.Context()), "a Stop after a completed Stop returns nil")

	js, err := client.JetStream()
	require.NoError(t, err)
	consumer, err := js.Consumer(t.Context(), captureStream, observerDurable)
	require.NoError(t, err, "Stop must keep the durable")
	info, err := consumer.Info(t.Context())
	require.NoError(t, err)
	assert.Equal(t, observerDurable, info.Config.Durable)
	assert.Equal(t, -1, info.Config.MaxDeliver,
		"a delivery limit would park the observer's own notices and could lose one")
	assert.Equal(t, jetstream.AckExplicitPolicy, info.Config.AckPolicy)
	assert.Equal(t, jetstream.DeliverAllPolicy, info.Config.DeliverPolicy)
	assert.Equal(t, noticePrefix+".>", info.Config.FilterSubject)
}

func TestTwoObserversShareOneDurable(t *testing.T) {
	url := shared.Reset(t)
	first := natsfixture.Open(t, url, openClient)
	second := natsfixture.Open(t, url, openClient)
	ensureStreams(t, first)
	registry := metric.NewMetricsRegistry()
	firstLogger, firstLogs := newRecordingLogger()
	secondLogger, secondLogs := newRecordingLogger()
	startObserver(t, first, registry, firstLogger)
	startObserver(t, second, registry, secondLogger)

	parkOne(t, first, "SHARED_DURABLE", "shared-durable")
	awaitNoticeStored(t, first, "SHARED_DURABLE", "shared-durable")
	awaitAllHandled(t, first)

	js, err := first.JetStream()
	require.NoError(t, err)
	capture, err := js.Stream(t.Context(), captureStream)
	require.NoError(t, err)
	lister := capture.ConsumerNames(t.Context())
	var names []string
	for name := range lister.Name() {
		names = append(names, name)
	}
	require.NoError(t, lister.Err())
	assert.Equal(t, []string{observerDurable}, names, "both observers must bind the one durable")
	// The acknowledgement awaited above follows the count and the log record, and nothing is
	// pending or awaiting acknowledgement, so no other delivery of the notice is in flight.
	assert.Equal(t, 1.0, counterSum(t, registry, exhaustionsName))
	handled := len(firstLogs.withAttr("stream", "SHARED_DURABLE")) + len(secondLogs.withAttr("stream", "SHARED_DURABLE"))
	assert.Equal(t, 1, handled, "one of the two observers handles the notice, once")
}

func TestSecondObserverOnOneConnectionRefused(t *testing.T) {
	client := fixtureClient(t)
	ensureStreams(t, client)
	registry := metric.NewMetricsRegistry()
	firstLogger, firstLogs := newRecordingLogger()
	startObserver(t, client, registry, firstLogger)

	secondLogger, _ := newRecordingLogger()
	second, err := New(client, registry, secondLogger)
	require.NoError(t, err)
	err = second.Start(t.Context())
	require.Error(t, err)
	assert.True(t, errs.IsInvalid(err), "a second observer on one connection is refused as invalid input, got %v", err)
	require.NoError(t, second.Stop(t.Context()), "a refused observer holds nothing to stop")

	parkOne(t, client, "AFTER_REFUSAL", "after-refusal")
	awaitNoticeStored(t, client, "AFTER_REFUSAL", "after-refusal")
	awaitAllHandled(t, client)
	// The acknowledgement awaited above follows the count and the log record.
	got, ok := counterValue(t, registry, exhaustionsName, occurrenceLabels("AFTER_REFUSAL", "after-refusal"))
	assert.True(t, ok, "the running observer stopped counting after the refusal")
	assert.Equal(t, 1.0, got)
	assert.Len(t, firstLogs.withAttr("stream", "AFTER_REFUSAL"), 1)
}

func TestStartRefusedWhenCaptureStreamIsMissing(t *testing.T) {
	client := fixtureClient(t)
	logger, _ := newRecordingLogger()
	observer, err := New(client, metric.NewMetricsRegistry(), logger)
	require.NoError(t, err)

	err = observer.Start(t.Context())
	require.ErrorIs(t, err, natsclient.ErrStreamNotVisible)
	require.NoError(t, observer.Stop(t.Context()), "a refused start holds nothing to stop")

	js, err := client.JetStream()
	require.NoError(t, err)
	_, err = js.Stream(t.Context(), captureStream)
	assert.ErrorIs(t, err, jetstream.ErrStreamNotFound, "the observer must not create its stream")
	// Nothing is held on the connection: once the stream exists, another observer starts on it.
	ensureStreams(t, client)
	startObserver(t, client, metric.NewMetricsRegistry(), logger)
}

// blockingHandler holds the first record naming stream until release is closed: a handler of
// the observer logging that notice is running until then. entered is closed when the record
// arrives; returned is closed once the hold ends and the record is passed on.
type blockingHandler struct {
	slog.Handler
	stream   string
	once     sync.Once
	entered  chan struct{}
	release  chan struct{}
	returned chan struct{}
}

func (h *blockingHandler) Handle(ctx context.Context, r slog.Record) error {
	hold := false
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "stream" && a.Value.String() == h.stream {
			hold = true
		}
		return true
	})
	if hold {
		first := false
		h.once.Do(func() { first = true })
		if first {
			close(h.entered)
			<-h.release
			defer close(h.returned)
		}
	}
	return h.Handler.Handle(ctx, r)
}

func TestStopJoinsHandlers(t *testing.T) {
	client := fixtureClient(t)
	ensureStreams(t, client)
	registry := metric.NewMetricsRegistry()
	_, firstLogs := newRecordingLogger()
	blocking := &blockingHandler{
		Handler: firstLogs, stream: "BEFORE_STOP",
		entered: make(chan struct{}), release: make(chan struct{}), returned: make(chan struct{}),
	}
	first, err := New(client, registry, slog.New(blocking))
	require.NoError(t, err)
	require.NoError(t, first.Start(t.Context()))
	parkOne(t, client, "BEFORE_STOP", "before-stop")
	<-blocking.entered

	// A handler is running, held in its log call, so a Stop whose context has ended cannot
	// finish: it returns that context's error.
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, first.Stop(ended), context.Canceled, "Stop returned while a handler was running")
	require.ErrorIs(t, first.Stop(ended), context.Canceled,
		"a second Stop returned while a handler was running: the first was taken as finished")
	close(blocking.release)
	require.NoError(t, first.Stop(t.Context()), "a later Stop finishes the job")
	select {
	case <-blocking.returned:
	default:
		t.Fatal("Stop returned nil while a handler was still running")
	}

	// A nil Stop released the connection's claim on the durable, so a new observer starts at once.
	secondLogger, secondLogs := newRecordingLogger()
	startObserver(t, client, registry, secondLogger)

	parkOne(t, client, "AFTER_STOP", "after-stop")
	awaitNoticeStored(t, client, "AFTER_STOP", "after-stop")
	awaitAllHandled(t, client)
	// The acknowledgement awaited above follows the count and the log record.
	got, ok := counterValue(t, registry, exhaustionsName, occurrenceLabels("AFTER_STOP", "after-stop"))
	assert.True(t, ok, "the new observer did not count the next notice")
	assert.Equal(t, 1.0, got)
	assert.Len(t, secondLogs.withAttr("stream", "AFTER_STOP"), 1)
	assert.Empty(t, firstLogs.withAttr("stream", "AFTER_STOP"), "the stopped observer handled a notice")
	assert.Len(t, firstLogs.withAttr("stream", "BEFORE_STOP"), 1)
}
