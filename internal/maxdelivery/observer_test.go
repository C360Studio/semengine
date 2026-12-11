package maxdelivery

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

func TestNewRefusesMissingClientOrLogger(t *testing.T) {
	client, err := natsclient.NewClient("")
	require.NoError(t, err)
	logger, _ := newRecordingLogger()

	observer, err := New(nil, metric.NewMetricsRegistry(), logger)
	assert.Nil(t, observer)
	assert.True(t, errs.IsInvalid(err), "a nil client is refused as invalid input, got %v", err)
	assert.ErrorContains(t, err, "NATS client")

	observer, err = New(client, metric.NewMetricsRegistry(), nil)
	assert.Nil(t, observer)
	assert.True(t, errs.IsInvalid(err), "a nil logger is refused as invalid input, got %v", err)
	assert.ErrorContains(t, err, "logger")
}
