//go:build integration

package natsclient

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/pkg/errs"
)

// policyEntryPoints are the three exported calls that create a consumer from a
// StreamConsumerConfig, each called the way a product would.
func policyEntryPoints(client *Client) map[string]func(context.Context, StreamConsumerConfig) (jetstream.ConsumeContext, error) {
	handler := func(context.Context, jetstream.Msg) {}
	owner := PortConsumerContext{Component: "policy-names", Port: "work"}
	return map[string]func(context.Context, StreamConsumerConfig) (jetstream.ConsumeContext, error){
		"ConsumeStreamWithConfig": func(ctx context.Context, cfg StreamConsumerConfig) (jetstream.ConsumeContext, error) {
			return client.ConsumeStreamWithConfig(ctx, owner, cfg, handler)
		},
		"ConsumeStreamWithConfigContexts": func(ctx context.Context, cfg StreamConsumerConfig) (jetstream.ConsumeContext, error) {
			return client.ConsumeStreamWithConfigContexts(ctx, ctx, owner, cfg, handler)
		},
		"ConsumeInternalStreamWithConfig": func(ctx context.Context, cfg StreamConsumerConfig) (jetstream.ConsumeContext, error) {
			return client.ConsumeInternalStreamWithConfig(ctx, cfg, handler)
		},
	}
}

// TestIntegration_ConsumerSetupRefusesPolicyNames: a delivery or ack policy name
// the client cannot honour is refused as invalid input naming the field and the
// value, before the stream it was asked to create or the consumer exists. Every
// accepted name, and none, creates the consumer with that policy.
func TestIntegration_ConsumerSetupRefusesPolicyNames(t *testing.T) {
	ctx := t.Context()
	client, err := NewClient(startFixture(t).URL())
	require.NoError(t, err)
	require.NoError(t, client.Connect(ctx))
	defer closeClient(t, client)
	js, err := client.JetStream()
	require.NoError(t, err)

	config := func(stream, deliver, ack string) StreamConsumerConfig {
		subject := strings.ToLower(stream)
		return StreamConsumerConfig{
			StreamName: stream, ConsumerName: "policy-names", FilterSubject: subject,
			DeliverPolicy: deliver, AckPolicy: ack, AutoCreate: true,
			AutoCreateConfig: &StreamAutoCreateConfig{
				Subjects: []string{subject}, Storage: "memory",
				MaxAge: testStreamMaxAge, MaxBytes: testStreamMaxBytes,
			},
		}
	}

	refused := []struct{ name, deliver, ack, field, value string }{
		{"start_time", "by_start_time", "", "DeliverPolicy", "by_start_time"},
		{"deliver_typo", "nwe", "", "DeliverPolicy", "nwe"},
		{"ack_typo", "", "bogus", "AckPolicy", "bogus"},
	}
	index := 0
	for entry, consume := range policyEntryPoints(client) {
		for _, tc := range refused {
			t.Run(entry+"_refuses_"+tc.name, func(t *testing.T) {
				index++
				stream := fmt.Sprintf("REFUSED_%d", index)
				handle, consumeErr := consume(ctx, config(stream, tc.deliver, tc.ack))
				if handle != nil {
					drainNativeConsume(t, handle)
				}
				require.Error(t, consumeErr)
				require.True(t, errs.IsInvalid(consumeErr), "error %v is not classed invalid", consumeErr)
				require.Contains(t, consumeErr.Error(), tc.field)
				require.Contains(t, consumeErr.Error(), `"`+tc.value+`"`)

				_, streamErr := js.Stream(ctx, stream)
				require.True(t, errors.Is(streamErr, jetstream.ErrStreamNotFound),
					"stream %s after a refused setup: %v", stream, streamErr)
			})
		}

		accepted := []struct {
			deliver, ack string
			wantDeliver  jetstream.DeliverPolicy
			wantAck      jetstream.AckPolicy
		}{
			{"", "", jetstream.DeliverAllPolicy, jetstream.AckExplicitPolicy},
			{"all", "explicit", jetstream.DeliverAllPolicy, jetstream.AckExplicitPolicy},
			{"last", "all", jetstream.DeliverLastPolicy, jetstream.AckAllPolicy},
			{"last_per_subject", "none", jetstream.DeliverLastPerSubjectPolicy, jetstream.AckNonePolicy},
			{"new", "explicit", jetstream.DeliverNewPolicy, jetstream.AckExplicitPolicy},
		}
		for _, tc := range accepted {
			t.Run(fmt.Sprintf("%s_accepts_%q_%q", entry, tc.deliver, tc.ack), func(t *testing.T) {
				index++
				stream := fmt.Sprintf("ACCEPTED_%d", index)
				handle, consumeErr := consume(ctx, config(stream, tc.deliver, tc.ack))
				require.NoError(t, consumeErr)
				defer drainNativeConsume(t, handle)

				consumer, consumerErr := js.Consumer(ctx, stream, "policy-names")
				require.NoError(t, consumerErr)
				info, infoErr := consumer.Info(ctx)
				require.NoError(t, infoErr)
				require.Equal(t, tc.wantDeliver, info.Config.DeliverPolicy)
				require.Equal(t, tc.wantAck, info.Config.AckPolicy)
			})
		}
	}
}
