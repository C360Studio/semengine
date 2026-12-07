package follower

import (
	"bufio"
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
)

// pongWithholder is a NATS server for one client connection on a loopback listener. It answers the handshake and
// the first PING after it, so the first subscription registers, then withholds every later PONG until release,
// signalling each PING it withholds. It records every SUB line it reads.
type pongWithholder struct {
	listener net.Listener
	withheld chan struct{} // receives once for each PING withheld
	done     chan struct{} // closed when the serving goroutine has returned

	mu       sync.Mutex
	conn     net.Conn
	subs     []string // the subject of each SUB read, in order
	answer   bool     // answer each later PING as it is read
	waiting  int      // PINGs withheld and not yet answered
	answered int      // PINGs answered after the handshake
}

func newPongWithholder(t *testing.T) *pongWithholder {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	s := &pongWithholder{listener: listener, withheld: make(chan struct{}, 16), done: make(chan struct{})}
	go s.serve()
	t.Cleanup(func() {
		_ = listener.Close()
		s.mu.Lock()
		if s.conn != nil {
			_ = s.conn.Close()
		}
		s.mu.Unlock()
		<-s.done
	})
	return s
}

func (s *pongWithholder) url() string { return "nats://" + s.listener.Addr().String() }

func (s *pongWithholder) serve() {
	defer close(s.done)
	conn, err := s.listener.Accept()
	if err != nil {
		return
	}
	s.mu.Lock()
	s.conn = conn
	s.mu.Unlock()
	s.write(`INFO {"server_id":"withholder","version":"2.14.0","proto":1,"headers":true,"max_payload":1048576}` + "\r\n")
	r := bufio.NewReader(conn)
	handshake := true
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		if handshake {
			// nats.go sends CONNECT, then PING, and waits for this PONG before Connect returns.
			if line == "PING" {
				s.write("PONG\r\n")
				handshake = false
			}
			continue
		}
		s.mu.Lock()
		if f := strings.Fields(line); len(f) >= 3 && f[0] == "SUB" {
			s.subs = append(s.subs, f[1])
		}
		if line == "PING" {
			if s.answer || s.answered == 0 {
				s.answered++
				_, _ = s.conn.Write([]byte("PONG\r\n"))
			} else {
				s.waiting++
				s.withheld <- struct{}{}
			}
		}
		s.mu.Unlock()
	}
}

// release answers every withheld PING, oldest first, since nats.go matches each PONG to its oldest outstanding PING,
// and every later PING as it is read.
func (s *pongWithholder) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answer = true
	for ; s.waiting > 0; s.waiting-- {
		_, _ = s.conn.Write([]byte("PONG\r\n"))
	}
}

func (s *pongWithholder) write(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.conn.Write([]byte(text))
}

func (s *pongWithholder) subjects() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.subs...)
}

// TestServeQueriesReturnsSubscriptionsMadeBeforeAFailure: when a subscribe fails part way, ServeQueries returns that
// failure together with every subscription already made, and subscribes no later subject. The server registers the
// first subject and withholds the PONG that would register the second; the test ends the setup context once that
// PING is withheld, so the second subscribe fails with the context's error. The returned subscription then drains.
func TestServeQueriesReturnsSubscriptionsMadeBeforeAFailure(t *testing.T) {
	server := newPongWithholder(t)
	client, err := natsclient.NewClient(server.url(),
		natsclient.WithLogger(slog.New(slog.DiscardHandler)), natsclient.WithMaxReconnects(0))
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	t.Cleanup(func() {
		server.release()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = client.Close(ctx)
	})
	if err := client.Connect(t.Context()); err != nil {
		t.Fatalf("connect: %v", err)
	}

	var declared []string
	handlers := map[string]func(context.Context, []byte) ([]byte, error){}
	for _, verb := range graph.QueryVerbs() {
		if verb.Responder == graph.ResponderGraphIndex {
			declared = append(declared, verb.Subject)
			handlers[verb.Name] = func(context.Context, []byte) ([]byte, error) { return nil, nil }
		}
	}
	if len(declared) < 3 {
		t.Fatalf("graph-index declares %d verbs; this test needs at least 3", len(declared))
	}

	setup, cancel := context.WithCancel(t.Context())
	defer cancel()
	type result struct {
		subs []*natsclient.Subscription
		err  error
	}
	results := make(chan result, 1)
	go func() {
		subs, err := ServeQueries(setup, client, slog.New(slog.DiscardHandler), graph.ResponderGraphIndex, handlers)
		results <- result{subs, err}
	}()
	<-server.withheld // the second subscribe waits for its PONG
	cancel()
	got := <-results

	if !errors.Is(got.err, context.Canceled) {
		t.Fatalf("ServeQueries error = %v, want the second subscribe's context.Canceled", got.err)
	}
	if len(got.subs) != 1 || got.subs[0] == nil {
		t.Fatalf("ServeQueries returned %d subscriptions, want the one made before the failure", len(got.subs))
	}
	// The server read the second SUB before its PING, and ServeQueries had returned before reading this.
	if subjects := server.subjects(); len(subjects) != 2 || subjects[0] != declared[0] || subjects[1] != declared[1] {
		t.Fatalf("server read SUBs %v, want the first two declared subjects %v and nothing after", subjects, declared[:2])
	}

	server.release()
	if err := got.subs[0].Drain(t.Context()); err != nil {
		t.Fatalf("drain the subscription made before the failure: %v", err)
	}
}
