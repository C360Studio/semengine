package model

import (
	"testing"
)

// EndpointStatus.String must produce the lowercase Prometheus-friendly
// name. Drift here breaks dashboards silently.
func TestEndpointStatus_String(t *testing.T) {
	cases := []struct {
		s    EndpointStatus
		want string
	}{
		{StatusClosed, "closed"},
		{StatusOpen, "open"},
		{StatusHalfOpen, "half_open"},
		{EndpointStatus(99), "unknown"},
	}
	for _, c := range cases {
		if got := c.s.String(); got != c.want {
			t.Errorf("Status(%d).String() = %q, want %q", c.s, got, c.want)
		}
	}
}
