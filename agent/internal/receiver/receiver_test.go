package receiver

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/estvita/twenty-app-asterisk/agent/internal/dialer"
	"github.com/estvita/twenty-app-asterisk/agent/internal/twenty"
)

const (
	secret = "0123456789abcdef0123456789abcdef"
	call   = `{"extension":"100","number":"87010000001"}`
)

type fakeDialer struct{ calls []string }

func (*fakeDialer) Check(context.Context) dialer.Problem { return dialer.Forbidden }

func (d *fakeDialer) Dial(_ context.Context, extension, number string) dialer.Problem {
	d.calls = append(d.calls, extension+" "+number)
	if extension == "102" {
		return dialer.Unavailable
	}
	return ""
}

func signed(secret, path, body string, at time.Time) *http.Request {
	timestamp := strconv.FormatInt(at.Unix(), 10)
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("X-Asterisk-Timestamp", timestamp)
	r.Header.Set("X-Asterisk-Signature", twenty.Sign(secret, timestamp, path, []byte(body)))
	return r
}

func TestReceiver(t *testing.T) {
	d := &fakeDialer{}
	r := &Receiver{Secret: secret, Dialer: d, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	now := time.Now()
	otherPath := signed(secret, "/check", call, now)
	otherPath.URL.Path = "/dial"
	unsigned := httptest.NewRequest(http.MethodPost, "/dial", strings.NewReader(call))
	for _, c := range []struct {
		name    string
		request *http.Request
		status  int
		answer  string
	}{
		{"a call", signed(secret, "/dial", call, now), 200, `{"ok":true}`},
		{"the same request again", signed(secret, "/dial", call, now), 200, `{"ok":false,"problem":"RINGING"}`},
		{"the same call later", signed(secret, "/dial", call, now.Add(time.Second)), 200, `{"ok":true}`},
		{"an offline phone", signed(secret, "/dial", `{"extension":"102","number":"87010000001"}`, now), 200, `{"ok":false,"problem":"UNAVAILABLE"}`},
		{"a check", signed(secret, "/check", "{}", now), 200, `{"ok":false,"problem":"FORBIDDEN"}`},
		{"a check again", signed(secret, "/check", "{}", now), 200, `{"ok":false,"problem":"FORBIDDEN"}`},
		{"not JSON", signed(secret, "/dial", "call", now), 400, ""},
		{"a big body", signed(secret, "/dial", strings.Repeat(" ", maxBody+1), now), 400, ""},
		{"another secret", signed(strings.Repeat("x", 32), "/dial", call, now), 401, ""},
		{"a signature of another path", otherPath, 401, ""},
		{"an old request", signed(secret, "/dial", call, now.Add(-10*time.Minute)), 401, ""},
		{"no signature", unsigned, 401, ""},
		{"another page", signed(secret, "/", call, now), 404, ""},
		{"a browser", httptest.NewRequest(http.MethodGet, "/dial", nil), 404, ""},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, c.request)
		if w.Code != c.status || (c.answer != "" && strings.TrimSpace(w.Body.String()) != c.answer) {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body)
		}
	}
	if len(d.calls) != 3 {
		t.Errorf("calls %q", d.calls)
	}
	for signature := range r.used {
		r.used[signature] = now.Add(-time.Hour)
	}
	if r.repeated("new", now); len(r.used) != 1 {
		t.Errorf("%d old signatures are kept", len(r.used)-1)
	}
}

func TestListen(t *testing.T) {
	cert, key := writeCertificate(t, t.TempDir())
	listener, err := Listen("127.0.0.1:0", cert, key)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	r := &Receiver{Secret: secret, Dialer: &fakeDialer{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	go func() { r.Serve(ctx, listener); close(stopped) }()

	request := signed(secret, "/check", "{}", time.Now())
	out, err := http.NewRequest(http.MethodPost, "https://"+listener.Addr().String()+"/check", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	out.Header = request.Header
	resp, err := trusting(t, cert).Do(out)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status %d", resp.StatusCode)
	}
	stop()
	<-stopped
	if _, err := Listen("127.0.0.1:0", cert, cert); err == nil {
		t.Error("a certificate without its key is accepted")
	}
}
