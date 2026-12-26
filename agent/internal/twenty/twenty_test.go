package twenty

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/estvita/twenty-app-asterisk/agent/internal/calls"
	"github.com/estvita/twenty-app-asterisk/agent/internal/contexts"
)

const secret = "0123456789abcdef0123456789abcdef"

func TestVerify(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	header := func(timestamp string) http.Header {
		return http.Header{timestampHeader: {timestamp}, SignatureHeader: {Sign(secret, timestamp, "/dial", []byte("{}"))}}
	}
	for timestamp, want := range map[string]bool{
		"1800000000": true, "1799999701": true, "1800000299": true, "1799999699": false, "1800000301": false, "": false,
	} {
		if err := Verify(secret, "/dial", header(timestamp), []byte("{}"), now); (err == nil) != want {
			t.Errorf("%q: %v", timestamp, err)
		}
	}
	if Verify(secret, "/check", header("1800000000"), []byte("{}"), now) == nil ||
		Verify(secret, "/dial", header("1800000000"), []byte("[]"), now) == nil {
		t.Error("a wrong signature is accepted")
	}
	if err := Verify(secret, "/dial", http.Header{}, nil, now); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("a request without a signature: %v", err)
	}
}

func TestSendCall(t *testing.T) {
	call := calls.Call{ID: "1.1", Direction: calls.Inbound, Status: calls.NoAnswer, Number: "87010000001",
		StartedAt: time.Unix(1, 0).UTC(), EndedAt: time.Unix(2, 0).UTC(), Recording: "/var/spool/x.wav"}
	for name, c := range map[string]struct {
		status   int
		answer   string
		ok       bool
		rejected bool
		oneCall  bool
	}{
		"accepted":         {200, `{"id":"1.1"}`, true, false, false},
		"other page":       {200, `<html></html>`, false, false, false},
		"other call":       {200, `{"id":"1.2"}`, false, false, false},
		"redirect":         {302, ``, false, false, false},
		"app is missing":   {404, `{}`, false, false, false},
		"wrong signature":  {401, `{}`, false, false, false},
		"bad call":         {400, `{}`, false, true, true},
		"app cannot run":   {422, `{}`, false, false, false},
		"error in the app": {500, `{}`, false, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				if r.Method != http.MethodPost || r.URL.Path != "/s/asterisk/calls" {
					t.Errorf("%s %s", r.Method, r.URL.Path)
				}
				if r.Header.Get(SignatureHeader) != Sign(secret, r.Header.Get(timestampHeader), "/asterisk/calls", body) {
					t.Error("wrong signature")
				}
				if strings.Contains(string(body), "spool") {
					t.Errorf("the PBX path is sent: %s", body)
				}
				w.Header().Set("Location", "/login")
				w.WriteHeader(c.status)
				io.WriteString(w, c.answer)
			}))
			defer s.Close()
			err := NewClient(s.URL+"/s", secret, "test").SendCall(context.Background(), call)
			if (err == nil) != c.ok {
				t.Fatalf("error %v", err)
			}
			var e *Error
			if err != nil && (!errors.As(err, &e) || e.Rejected() != c.rejected || e.OneCall() != c.oneCall) {
				t.Errorf("error %+v", err)
			}
		})
	}
}

func TestSendRecording(t *testing.T) {
	const sound = "RIFF sound"
	for name, c := range map[string]struct {
		target   string
		status   int
		requests string
		ok       bool
	}{
		"uploaded":          {`{"file_id":"f1","url":"%s/file?token=key","content_type":"audio/x"}`, 204, "ask put confirm", true},
		"not needed":        {`null`, 0, "ask", true},
		"storage refuses":   {`{"file_id":"f1","url":"%s/file?token=key","content_type":"audio/x"}`, 400, "ask put", false},
		"storage is absent": {`{"file_id":"f1","url":"http://127.0.0.1:1/file?token=key","content_type":"audio/x"}`, 0, "ask", false},
	} {
		t.Run(name, func(t *testing.T) {
			var requests []string
			var s *httptest.Server
			s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				if r.Method == http.MethodPut {
					requests = append(requests, "put")
					if string(body) != sound || r.ContentLength != int64(len(sound)) || r.Header.Get("Content-Type") != "audio/x" ||
						r.Header.Get(SignatureHeader) != "" {
						t.Errorf("file %q with %v", body, r.Header)
					}
					w.WriteHeader(c.status)
					return
				}
				if r.Header.Get(SignatureHeader) != Sign(secret, r.Header.Get(timestampHeader), "/asterisk/recordings", body) {
					t.Error("wrong signature")
				}
				switch string(body) {
				case `{"call_id":"1.1","name":"a.wav","size":10}`:
					requests = append(requests, "ask")
					io.WriteString(w, `{"id":"1.1","upload":`+strings.Replace(c.target, "%s", s.URL, 1)+`}`)
				case `{"call_id":"1.1","name":"a.wav","size":10,"file_id":"f1"}`:
					requests = append(requests, "confirm")
					io.WriteString(w, `{"id":"1.1","upload":null}`)
				default:
					t.Errorf("body %s", body)
				}
			}))
			defer s.Close()
			// More is written to the file after its size was taken.
			err := NewClient(s.URL+"/s", secret, "test").SendRecording(context.Background(), "1.1", "a.wav",
				strings.NewReader(sound+" and more"), int64(len(sound)))
			if (err == nil) != c.ok || strings.Join(requests, " ") != c.requests {
				t.Errorf("requests %v, error %v", requests, err)
			}
			var e *Error
			if err != nil && (!errors.As(err, &e) || e.Rejected() || strings.Contains(err.Error(), "token")) {
				t.Errorf("error %v", err)
			}
		})
	}
}

func TestSync(t *testing.T) {
	answer := `{"contexts":{"from-pstn":"external"},"request":"r1"}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/s/asterisk/contexts" ||
			r.Header.Get(SignatureHeader) != Sign(secret, r.Header.Get(timestampHeader), "/asterisk/contexts", body) {
			t.Errorf("wrong request to %s", r.URL.Path)
		}
		if string(body) != `{"found":{"contexts":[{"name":"door","endpoints":["200"],"total":1}],"request":"r0"}}` {
			t.Errorf("body %s", body)
		}
		io.WriteString(w, answer)
	}))
	defer s.Close()
	report := contexts.Report{Found: &contexts.FoundList{
		Contexts: []contexts.Found{{Name: "door", Endpoints: []string{"200"}, Total: 1}}, Request: "r0"}}
	client := NewClient(s.URL+"/s", secret, "test")
	got, err := client.Sync(context.Background(), report)
	if err != nil || got.Request != "r1" || got.Contexts["from-pstn"] != contexts.External {
		t.Errorf("got %+v, %v", got, err)
	}
	for _, answer = range []string{`<html></html>`, `{}`} {
		if _, err := client.Sync(context.Background(), report); err == nil {
			t.Errorf("%s is accepted", answer)
		}
	}
}

// The app checks the same value (src/lib/signature.test.ts).
func TestSignatureVector(t *testing.T) {
	const want = "sha256=8c14ecc2a5c3828802986f7d8ee357774cd5ee8af5d0dab54f005399fed6ecc5"
	if got := Sign(secret, "1700000000", "/asterisk/calls", []byte(`{"id":"1.1"}`)); got != want {
		t.Errorf("got %s", got)
	}
}
