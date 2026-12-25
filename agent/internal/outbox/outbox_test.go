package outbox

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/estvita/twenty-app-asterisk/agent/internal/calls"
	"github.com/estvita/twenty-app-asterisk/agent/internal/twenty"
)

type fake struct {
	errs map[string]error
	sent []string
}

func (f *fake) send(_ context.Context, c calls.Call) error {
	f.sent = append(f.sent, c.ID)
	return f.errs[c.ID]
}

func open(t *testing.T, f *fake, ids ...string) *Outbox {
	o, err := Open(t.TempDir(), "call", f.send, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range ids {
		if err := o.Put(calls.Call{ID: id, EndedAt: time.Now().Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	return o
}

func count(t *testing.T, dir string) int {
	names, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	return len(names)
}

func TestPass(t *testing.T) {
	down := &twenty.Error{Reason: "connection refused"}
	broken := &twenty.Error{Status: 500}
	bad := &twenty.Error{Status: 400}
	for name, c := range map[string]struct {
		errs                  map[string]error
		sent, queued, failed  int
		wantLeft, wantReached bool
	}{
		"all accepted":         {nil, 4, 0, 0, false, true},
		"Twenty is down":       {map[string]error{"a": down}, 1, 4, 0, true, false},
		"one call breaks":      {map[string]error{"a": broken}, 4, 1, 0, true, true},
		"every call breaks":    {map[string]error{"a": broken, "b": broken, "c": broken, "d": broken}, 3, 4, 0, true, false},
		"one call is rejected": {map[string]error{"b": bad}, 4, 0, 1, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fake{errs: c.errs}
			o := open(t, f, "a", "b", "c", "d")
			left, reached := o.pass(context.Background())
			if left != c.wantLeft || reached != c.wantReached || len(f.sent) != c.sent ||
				count(t, o.queue) != c.queued || count(t, o.failed) != c.failed {
				t.Errorf("left %v, reached %v, sent %v, queued %d, failed %d", left, reached, f.sent, count(t, o.queue), count(t, o.failed))
			}
			if f.sent[0] != "a" {
				t.Errorf("the oldest call goes first, sent %v", f.sent)
			}
		})
	}
}

func TestFailingCallsDoNotHoldUpOthers(t *testing.T) {
	broken := &twenty.Error{Status: 500}
	f := &fake{errs: map[string]error{"a": broken, "b": broken, "c": broken}}
	o := open(t, f, "a", "b", "c", "d", "e")
	o.pass(context.Background())
	o.pass(context.Background())
	if got := strings.Join(f.sent, ""); got != "abcdeabc" || count(t, o.queue) != 3 {
		t.Errorf("sent %s, queued %d", got, count(t, o.queue))
	}
}

func TestOldAndBrokenCallsAreSetAside(t *testing.T) {
	o := open(t, &fake{errs: map[string]error{"old/../1": &twenty.Error{Status: 500}}})
	if err := o.Put(calls.Call{ID: "old/../1", EndedAt: time.Now().Add(-maxAge - time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(o.queue, "1-x.json"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if left, _ := o.pass(context.Background()); left || count(t, o.failed) != 2 || count(t, o.queue) != 0 {
		t.Errorf("queued %d, failed %d", count(t, o.queue), count(t, o.failed))
	}
}
