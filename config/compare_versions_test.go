package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestCompareVersions: versions order by number, part by part, and one that is not three plain
// numbers is an error on either side, never an order.
//
// spec: config-manager / Versions compare as semantic versions
func TestCompareVersions(t *testing.T) {
	for _, tt := range []struct {
		older, newer string
	}{
		{"1.2.0", "1.10.0"},
		{"0.0.0", "0.0.1"},
		{"1.9.9", "2.0.0"},
		{"v1.0.0", "1.0.1"},
		{"2025.12.31", "2026.1.5"},
	} {
		got, err := CompareVersions(tt.newer, tt.older)
		require.NoError(t, err)
		require.Equal(t, 1, got, "%s is newer than %s", tt.newer, tt.older)
		got, err = CompareVersions(tt.older, tt.newer)
		require.NoError(t, err)
		require.Equal(t, -1, got, "%s is older than %s", tt.older, tt.newer)
	}
	got, err := CompareVersions("v1.0.0", "1.0.0")
	require.NoError(t, err)
	require.Zero(t, got)

	for _, malformed := range []string{
		"", "latest", "1.0", "1.0.0.0", "1.0.0-beta.1", "1..0", "1.0. 1",
		"-1.0.0", "2.0.-1", "2.0.-0", "+2.0.0", "2.+1.0", "02.0.0", "2.01.0", "2.0.00", "2026.01.05",
	} {
		_, err := CompareVersions(malformed, "1.0.0")
		require.ErrorContains(t, err, "'"+malformed+"'", "the error names the version %q", malformed)
		_, err = CompareVersions("1.0.0", malformed)
		require.ErrorContains(t, err, "'"+malformed+"'", "the error names the version %q", malformed)
	}
}
