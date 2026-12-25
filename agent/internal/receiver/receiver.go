// Package receiver takes the requests of the Asterisk app of Twenty over HTTP.
package receiver

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/estvita/twenty-app-asterisk/agent/internal/dialer"
	"github.com/estvita/twenty-app-asterisk/agent/internal/twenty"
)

const (
	dialPath  = "/dial"
	checkPath = "/check"

	maxBody = 4 << 10
	// Longer than a signature is valid.
	rememberFor = 15 * time.Minute
)

type Dialer interface {
	Check(ctx context.Context) dialer.Problem
	Dial(ctx context.Context, extension, number string) dialer.Problem
}

type Receiver struct {
	Secret string
	Dialer Dialer
	Log    *slog.Logger

	mu sync.Mutex
	// used holds the signatures of the recent requests: a copied request must not ring the phone again.
	used map[string]time.Time
}

type answer struct {
	OK      bool           `json:"ok"`
	Problem dialer.Problem `json:"problem,omitempty"`
}

// Listen opens the port. With a certificate the requests are encrypted; it is read anew for each connection, so a
// renewed one needs no restart.
func Listen(address, cert, key string) (net.Listener, error) {
	if cert != "" {
		if _, err := tls.LoadX509KeyPair(cert, key); err != nil {
			return nil, err
		}
	}
	listener, err := net.Listen("tcp", address)
	if err != nil || cert == "" {
		return listener, err
	}
	return tls.NewListener(listener, &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		pair, err := tls.LoadX509KeyPair(cert, key)
		return &pair, err
	}}), nil
}

// Serve answers until ctx is done.
func (r *Receiver) Serve(ctx context.Context, listener net.Listener) {
	server := &http.Server{Handler: r, ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second,
		IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10,
		// Scanners of the internet would fill the log with failed handshakes.
		ErrorLog: slog.NewLogLogger(r.Log.Handler(), slog.LevelDebug)}
	stop := context.AfterFunc(ctx, func() { server.Close() })
	defer stop()
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		r.Log.Error("requests of Twenty are not received any more", "error", err)
	}
}

func (r *Receiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	path := req.URL.Path
	if req.Method != http.MethodPost || (path != dialPath && path != checkPath) {
		http.NotFound(w, req)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, maxBody))
	if err != nil {
		http.Error(w, "cannot read the request", http.StatusBadRequest)
		return
	}
	now := time.Now()
	if err := twenty.Verify(r.Secret, path, req.Header, body, now); err != nil {
		r.Log.Warn("a request is refused", "from", req.RemoteAddr, "reason", err)
		http.Error(w, "refused", http.StatusUnauthorized)
		return
	}
	if path == checkPath {
		reply(w, r.Dialer.Check(req.Context()))
		return
	}
	if r.repeated(req.Header.Get(twenty.SignatureHeader), now) {
		reply(w, dialer.Ringing)
		return
	}
	var call struct{ Extension, Number string }
	if json.Unmarshal(body, &call) != nil {
		http.Error(w, "not JSON", http.StatusBadRequest)
		return
	}
	reply(w, r.Dialer.Dial(req.Context(), call.Extension, call.Number))
}

func (r *Receiver) repeated(signature string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.used == nil {
		r.used = map[string]time.Time{}
	}
	for old, at := range r.used {
		if now.Sub(at) > rememberFor {
			delete(r.used, old)
		}
	}
	_, seen := r.used[signature]
	r.used[signature] = now
	return seen
}

func reply(w http.ResponseWriter, problem dialer.Problem) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(answer{problem == "", problem})
}
