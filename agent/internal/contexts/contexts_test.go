package contexts

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/estvita/twenty-app-asterisk/agent/internal/ami"
)

// pbx answers like Asterisk with PJSIP phones and without chan_sip.
type pbx struct {
	contexts map[string]string
	refuse   string
}

func (p pbx) Query(_ context.Context, action string, fields ...string) ([]ami.Message, error) {
	switch {
	case p.refuse != "":
		return nil, &ami.ResponseError{Message: p.refuse}
	case action == "PJSIPShowEndpoints":
		answer := []ami.Message{{"response": "Success"}}
		for name := range p.contexts {
			answer = append(answer, ami.Message{"event": "EndpointList", "objectname": name})
		}
		return append(answer, ami.Message{"event": "EndpointListComplete"}), nil
	case action == "PJSIPShowEndpoint":
		return []ami.Message{{"response": "Success"}, {"event": "AuthDetail", "password": "p"},
			{"event": "EndpointDetail", "context": p.contexts[fields[1]]}}, nil
	}
	return nil, &ami.ResponseError{Message: "Invalid/unknown command: " + action}
}

var office = pbx{contexts: map[string]string{"100": "from-internal", "101": "from-internal", "trunk": "from-pstn"}}

func TestDiscover(t *testing.T) {
	found, err := Discover(context.Background(), office)
	if err != nil {
		t.Fatal(err)
	}
	want := []Found{{"dahdi", []string{"1"}, 1}, {"from-internal", []string{"100", "101"}, 2}, {"from-pstn", []string{"trunk"}, 1}}
	if got := merge(found, map[string][]string{"dahdi": {"1"}, "from-internal": {"100"}}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	if _, err := Discover(context.Background(), pbx{refuse: "Permission denied"}); err == nil {
		t.Error("a refusal looks like an empty PBX")
	}
	if found, err := Discover(context.Background(), pbx{refuse: "No endpoints found"}); err != nil || len(found) != 0 {
		t.Errorf("got %v, %v", found, err)
	}
}

func TestFindPhone(t *testing.T) {
	if channel, used, err := FindPhone(t.Context(), office, "101"); channel != "PJSIP/101" || used != "from-internal" || err != nil {
		t.Errorf("got %q in %q, %v", channel, used, err)
	}
	if _, _, err := FindPhone(t.Context(), pbx{refuse: "Peer 300 not found."}, "300"); !errors.Is(err, ErrNoPhone) {
		t.Errorf("missing phone: %v", err)
	}
	var refused *ami.ResponseError
	if _, _, err := FindPhone(t.Context(), pbx{refuse: "Permission denied"}, "101"); !errors.As(err, &refused) {
		t.Errorf("no permission: %v", err)
	}
}

// app plays Twenty: each answer is given to one check.
type app struct {
	reports chan Report
	answers chan Answer
}

func (a app) Sync(ctx context.Context, report Report) (Answer, error) {
	a.reports <- report
	select {
	case answer := <-a.answers:
		return answer, nil
	case <-ctx.Done():
		return Answer{}, ctx.Err()
	}
}

func (a app) next(t *testing.T) Report {
	t.Helper()
	select {
	case report := <-a.reports:
		return report
	case <-time.After(5 * time.Second):
		t.Fatal("the agent did not ask")
		return Report{}
	}
}

func (r Report) names() string {
	if r.Found == nil {
		return "-"
	}
	names := []string{}
	for _, found := range r.Found.Contexts {
		names = append(names, found.Name)
	}
	return strings.Join(names, " ") + "|" + r.Found.Problem + "|" + r.Found.Request
}

func TestSync(t *testing.T) {
	twenty := app{make(chan Report), make(chan Answer)}
	applied := make(chan Rules, 10)
	file := filepath.Join(t.TempDir(), "contexts.json")
	newSyncer := func(every time.Duration) *Syncer {
		return &Syncer{Client: twenty, Every: every, File: file, Apply: func(r Rules) { applied <- r },
			Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	}
	s := newSyncer(time.Hour)
	s.Start()
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { s.Run(ctx); close(stopped) }()

	step := func(want string, answer Answer) {
		t.Helper()
		if got := twenty.next(t).names(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		twenty.answers <- answer
	}
	rules := Rules{"from-pstn": External, "from-internal": Internal}
	step("-", Answer{Contexts: Rules{}})
	if got := <-applied; len(got) != 0 {
		t.Errorf("applied %v", got)
	}
	s.Connected(office)
	step("from-internal from-pstn||", Answer{Contexts: rules})
	if got := <-applied; !reflect.DeepEqual(got, rules) {
		t.Errorf("applied %v", got)
	}
	s.Seen("dahdi", "1")
	// The button is pressed: the agent looks again at once and names the press.
	step("dahdi from-internal from-pstn||", Answer{Contexts: rules, Request: "r1"})
	step("dahdi from-internal from-pstn||r1", Answer{Contexts: rules, Request: "r1"})
	// Without a connection the known contexts stay and the page learns the reason.
	s.Lost()
	s.Seen("gate", "2")
	step("dahdi from-internal from-pstn gate||r1", Answer{Contexts: rules, Request: "r2"})
	step("dahdi from-internal from-pstn gate|DISCONNECTED|r2", Answer{Contexts: rules, Request: "r2"})
	cancel()
	<-stopped
	if len(applied) != 0 {
		t.Errorf("the same rules are applied again: %v", <-applied)
	}

	newSyncer(time.Hour).Start()
	if got := <-applied; !reflect.DeepEqual(got, rules) {
		t.Errorf("kept %v", got)
	}
}
