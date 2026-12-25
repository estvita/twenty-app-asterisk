package dialer

import (
	"context"
	"io"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/estvita/twenty-app-asterisk/agent/internal/ami"
)

// pbx has the PJSIP phone 100 and the SIP phone 200.
type pbx struct {
	// after is when the phone answers with result.
	after  time.Duration
	result ami.Message
	err    error

	forbidden bool
	started   []string
}

func (p *pbx) Query(_ context.Context, action string, fields ...string) ([]ami.Message, error) {
	if p.forbidden {
		return nil, &ami.ResponseError{Message: "Permission denied"}
	}
	switch action + " " + strings.Join(fields, " ") {
	case "PJSIPShowEndpoint Endpoint 100":
		return []ami.Message{{"response": "Success"}, {"event": "AorDetail"}, {"context": "from-internal"}}, nil
	case "SIPshowpeer Peer 200":
		return []ami.Message{{"response": "Success", "context": "office"}}, nil
	}
	return nil, &ami.ResponseError{Message: "Unable to retrieve endpoint"}
}

func (p *pbx) Originate(ctx context.Context, fields ...string) (ami.Message, error) {
	p.started = append(p.started, strings.Join(fields, " "))
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(p.after):
		return p.result, p.err
	}
}

func newDialer(p Asterisk) *Dialer {
	d := &Dialer{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if p != nil {
		d.Connected(p)
	}
	return d
}

func TestDial(t *testing.T) {
	for name, c := range map[string]struct {
		pbx       *pbx
		extension string
		want      Problem
	}{
		"the phone rings":            {&pbx{after: 10 * time.Second, result: ami.Message{"response": "Success"}}, "100", ""},
		"picked up at once":          {&pbx{result: ami.Message{"response": "Success"}}, "100", ""},
		"busy or offline":            {&pbx{result: ami.Message{"response": "Failure"}}, "100", Unavailable},
		"no such phone":              {&pbx{}, "300", NoPhone},
		"no system permission":       {&pbx{forbidden: true}, "100", Forbidden},
		"no originate permission":    {&pbx{err: &ami.ResponseError{Message: "Permission denied"}}, "100", Forbidden},
		"the connection breaks":      {&pbx{err: ami.ErrClosed}, "100", Disconnected},
		"the PBX refuses the action": {&pbx{err: &ami.ResponseError{Message: "Channel not specified"}}, "100", Failed},
		"no answer from the PBX":     {&pbx{after: time.Minute}, "100", ""},
	} {
		synctest.Test(t, func(t *testing.T) {
			started := time.Now()
			if got := newDialer(c.pbx).Dial(t.Context(), c.extension, "87010000001"); got != c.want {
				t.Errorf("%s: problem %q", name, got)
			}
			if waited := time.Since(started); waited > firstAnswer {
				t.Errorf("%s: Twenty waited %s", name, waited)
			}
			time.Sleep(time.Minute)
		})
	}
	if got := newDialer(nil).Dial(t.Context(), "100", "87010000001"); got != Disconnected {
		t.Errorf("without a connection: %q", got)
	}
}

// The employee's phone rings first and calls the client from its own context.
func TestOriginate(t *testing.T) {
	p := &pbx{result: ami.Message{"response": "Success"}}
	d := newDialer(p)
	for _, extension := range []string{"100", "200"} {
		if problem := d.Dial(t.Context(), extension, "+77010000001"); problem != "" {
			t.Fatal(problem)
		}
	}
	want := []string{
		`Channel PJSIP/100 Context from-internal Exten +77010000001 Priority 1 Timeout 20000 CallerID "+77010000001" <100>`,
		`Channel SIP/200 Context office Exten +77010000001 Priority 1 Timeout 20000 CallerID "+77010000001" <200>`,
	}
	if !slices.Equal(p.started, want) {
		t.Errorf("got %q", p.started)
	}
}

func TestSecondClick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &pbx{after: 10 * time.Second}
		d := newDialer(p)
		var got []Problem
		for _, pause := range []time.Duration{0, 0, 10 * time.Second} {
			time.Sleep(pause)
			got = append(got, d.Dial(t.Context(), "100", "87010000001"))
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if !slices.Equal(got, []Problem{"", Ringing, ""}) || len(p.started) != 2 {
			t.Errorf("problems %q, calls %d", got, len(p.started))
		}
	})
}

func TestInvalid(t *testing.T) {
	p := &pbx{}
	d := newDialer(p)
	for _, c := range [][2]string{
		{"", "87010000001"}, {"100&101", "87010000001"}, {"trunk/sip:1", "87010000001"}, {"100@x", "87010000001"},
		{"100", ""}, {"100", "s"}, {"100", "*98"}, {"100", "870,1"}, {"100", "8701\r\nAction: Command"},
	} {
		if got := d.Dial(t.Context(), c[0], c[1]); got != Failed {
			t.Errorf("%q: %q", c, got)
		}
	}
	if len(p.started) != 0 {
		t.Errorf("calls %q", p.started)
	}
}

type commands ami.Message

func (c commands) Query(context.Context, string, ...string) ([]ami.Message, error) {
	return []ami.Message{ami.Message(c)}, nil
}
func (c commands) Originate(context.Context, ...string) (ami.Message, error) { return nil, nil }

func TestCheck(t *testing.T) {
	all := commands{"originate": "Originate a call.", "pjsipshowendpoint": "Detail listing.", "sipshowpeer": "Show."}
	without := func(keys ...string) commands {
		c := maps.Clone(all)
		for _, key := range keys {
			delete(c, key)
		}
		return c
	}
	for want, asterisk := range map[Problem][]Asterisk{
		"":           {all, without("sipshowpeer"), without("pjsipshowendpoint")},
		Forbidden:    {without("originate"), without("sipshowpeer", "pjsipshowendpoint"), &pbx{forbidden: true}},
		Disconnected: {nil},
	} {
		for _, a := range asterisk {
			if got := newDialer(a).Check(t.Context()); got != want {
				t.Errorf("%v: got %q, want %q", a, got, want)
			}
		}
	}
}
