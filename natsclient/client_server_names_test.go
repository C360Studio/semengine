package natsclient

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"testing"

	"github.com/c360studio/semengine/pkg/errs"
	natsserver "github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
)

const unreadable = "[unreadable server URL]"

// debugLog is a logger that keeps every record as text. slog's handler
// serializes the writes; read the buffer once no client goroutine can log.
func debugLog() (*slog.Logger, *bytes.Buffer) {
	var logged bytes.Buffer
	return slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})), &logged
}

// requireHoldsNone reports any of secrets in text, whatever its case: url.Parse
// lowercases a scheme.
func requireHoldsNone(t *testing.T, what, text string, secrets ...string) {
	t.Helper()
	for _, secret := range secrets {
		require.NotContains(t, strings.ToLower(text), strings.ToLower(secret), "%s holds part of the credential", what)
	}
}

// A connected client has written all three lines that name its servers.
func TestLogsNameServersWithoutTheToken(t *testing.T) {
	const token = "zqtoken"
	server, err := natsserver.NewServer(&natsserver.Options{
		Host: "127.0.0.1", Port: -1, NoLog: true, NoSigs: true, Authorization: token,
	})
	require.NoError(t, err)
	server.Start()
	t.Cleanup(func() {
		server.Shutdown()
		server.WaitForShutdown()
	})
	require.True(t, server.ReadyForConnections(lifecycleBound), "embedded server not ready")
	address := server.Addr().String()
	url := "nats://" + token + "@" + address

	logger, logged := debugLog()
	client, err := NewClient(url, WithLogger(logger))
	require.NoError(t, err)
	require.NoError(t, client.Connect(t.Context()))
	// Close returns nil only after every goroutine that could log has finished.
	require.NoError(t, client.Close(t.Context()))

	text := logged.String()
	for _, message := range []string{"Created NATS client", "Connecting to NATS", "Successfully connected to NATS"} {
		require.Contains(t, text, `msg="`+message+`" urls=nats://`+address+"\n")
	}
	requireHoldsNone(t, "the log", text, token)
	require.Equal(t, url, client.URLs(), "URLs must return the URLs as given")
}

func TestServerNames(t *testing.T) {
	tests := []struct {
		name, urls, want string
		readable         bool
	}{
		{"no credential", "nats://a:1", "nats://a:1", true},
		{"user and password", "nats://user:pass@a:1", "nats://a:1", true},
		{"token", "nats://tok@a:1", "nats://a:1", true},
		{"percent-encoded token", "nats://t%2Fo%2Ck@a:1", "nats://a:1", true},
		{"no scheme", "user:pass@a:1", "nats://a:1", true},
		{"no port", "tls://tok@a", "tls://a", true},
		{"websocket path and query", "wss://tok@a:443/path?key=value", "wss://a:443", true},
		{"list", "nats://a:1, b:1,,nats://c:1", "nats://a:1,nats://b:1,nats://c:1", true},
		{"list with user info on its first entry", "nats://tok@a:1,nats://b:1", "nats://a:1,nats://b:1", true},
		{"list with user info on its second entry", "nats://a:1,nats://tok@b:1", unreadable, false},
		{"list with one bad entry", "nats://a:1,nats://b:bad", "nats://a:1," + unreadable, false},
		{"comma in a token", "nats://tok,en@a:1", unreadable, false},
		{"comma in a password before digits", "nats://user:1234,rest@a:1", unreadable, false},
		{"scheme in a password", "nats://user:pa,MARKER,nats://tail@host:1", unreadable, false},
		{"scheme in a token", "nats://MARKER.invalid,nats://tail@host:1", unreadable, false},
		{"host before a slash", "nats://user:12/34@a:1", unreadable, false},
		{"host before a question mark", "nats://user:12?34@a:1", unreadable, false},
		{"host before a hash", "nats://user:12#34@a:1", unreadable, false},
		{"unknown scheme", "tok://en@a:1", unreadable, false},
		{"no host", "nats://", unreadable, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			names, readable := serverNames(tt.urls)
			require.Equal(t, tt.want, names)
			require.Equal(t, tt.readable, readable)
		})
	}
}

// Every credential of up to three pieces, unescaped, in each shape a URL or a
// list takes. The marker stands for any part of a credential, and no host,
// scheme or placeholder holds it.
func TestServerNamesHoldNoPartOfACredential(t *testing.T) {
	const marker = "Z"
	pieces := []string{
		marker, "1", ",", "/", "?", "#", "@", ":", "%", "://", " ", "[", "]", `\`, ",nats://", ",ws://",
	}
	shapes := []string{
		"nats://C@h:1", "C@h:1", "user:C@h:1", "nats://user:C@h:1", "ws://C@h:1/p", "nats://C@h:bad",
		"nats://a:1,nats://C@h:1", "nats://C@h:1,nats://tok@b:1", "a:1,C@h:1", "C@h:1,C@b:1",
	}
	checked := 0
	var walk func(credential string, left int)
	walk = func(credential string, left int) {
		if strings.Contains(credential, marker) {
			for _, shape := range shapes {
				urls := strings.ReplaceAll(shape, "C", credential)
				names, _ := serverNames(urls)
				if strings.Contains(strings.ToUpper(names), marker) {
					t.Fatalf("serverNames(%q) = %q holds part of the credential", urls, names)
				}
				checked++
			}
		}
		if left == 0 {
			return
		}
		for _, piece := range pieces {
			walk(credential+piece, left-1)
		}
	}
	walk("", 3)
	require.Equal(t, 7530, checked, "inputs checked")
}

// lookupFailure is the failure a dial returns when host does not resolve.
func lookupFailure(host string) error {
	return &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}}
}

func TestConnectErrorQuotesNoCredential(t *testing.T) {
	tests := []struct {
		name, urls string
		dialErr    error // what every dial returns; nil where the URLs must fail before one
		secrets    []string
	}{
		{"slash in a password", "nats://user:zqa/zqb@host:1", nil, []string{"zq"}},
		{"comma in a token, bad port", "nats://zqa,zqb@host:bad", nil, []string{"zq"}},
		{"comma in a token", "nats://zqa,zqb@host:1", lookupFailure("zqa"), []string{"zq"}},
		{"slash in a token", "nats://zqa.invalid/zqb@host:1", lookupFailure("zqa.invalid"), []string{"zq"}},
		{"slash after digits in a password", "nats://user:98765/zqb@host:1",
			&net.OpError{Op: "dial", Net: "tcp", Err: &net.AddrError{Err: "invalid port", Addr: "98765"}},
			[]string{"98765", "zq"}},
		{"list with one bad entry", "nats://zqa@host:1,nats://b:bad", nil, []string{"zq"}},
		{"scheme in a password", "nats://user:pa,MARKER,nats://tail@host:1", nil, []string{"MARKER", ":pa", "tail"}},
		{"scheme in a token", "nats://MARKER.invalid,nats://tail@host:1", lookupFailure("MARKER.invalid"),
			[]string{"MARKER", "tail"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logger, logged := debugLog()
			client, err := NewClient(tt.urls, WithLogger(logger))
			require.NoError(t, err)
			dials := 0
			client.netDial = func(*net.Dialer, string, string) (net.Conn, error) {
				dials++
				return nil, tt.dialErr
			}

			err = client.Connect(t.Context())

			require.ErrorIs(t, err, errServerURLs)
			require.True(t, errs.IsTransient(err), "the error must stay transient: %v", err)
			requireHoldsNone(t, "the error", err.Error(), tt.secrets...)
			requireHoldsNone(t, "the log", logged.String(), tt.secrets...)
			require.Equal(t, tt.dialErr != nil, dials > 0, "whether Connect dialled")
		})
	}
}

// A failure of readable URLs keeps its cause.
func TestConnectErrorKeepsTheCauseOfReadableURLs(t *testing.T) {
	t.Run("nothing listens", func(t *testing.T) {
		client, err := NewClient(strings.Replace(refusedNATSURL(t), "nats://", "nats://tok@", 1))
		require.NoError(t, err)
		require.ErrorIs(t, client.Connect(t.Context()), nats.ErrNoServers)
	})
	t.Run("lookup fails", func(t *testing.T) {
		client, err := NewClient("nats://tok@no.such.invalid:1")
		require.NoError(t, err)
		client.netDial = func(*net.Dialer, string, string) (net.Conn, error) {
			return nil, lookupFailure("no.such.invalid")
		}
		require.ErrorContains(t, client.Connect(t.Context()), "lookup no.such.invalid: no such host")
	})
}

// An ended context is reported as such, even where the URLs are unreadable.
func TestConnectReportsItsContextForUnreadableURLs(t *testing.T) {
	client, err := NewClient("nats://tok,en@host:1")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client.netDial = func(d *net.Dialer, _, _ string) (net.Conn, error) {
		cancel()
		<-d.Cancel // Connect's cut ends the dial once the context has ended
		return nil, errors.New("dial cancelled")
	}

	err = client.Connect(ctx)

	require.ErrorIs(t, err, context.Canceled)
	require.NotErrorIs(t, err, errServerURLs)
}
