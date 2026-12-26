package calls

import (
	"io"
	"log/slog"
	"maps"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/estvita/twenty-app-asterisk/agent/internal/ami"
	"github.com/estvita/twenty-app-asterisk/agent/internal/contexts"
)

var start = time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)

type bench struct {
	*testing.T
	now     time.Time
	tracker *Tracker
	done    []Call
	seen    []string
}

func newBench(t *testing.T) *bench {
	b := &bench{T: t, now: start}
	b.tracker = NewTracker(Options{
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Finished: func(c Call) { b.done = append(b.done, c) },
		Seen:     func(name, endpoint string) { b.seen = append(b.seen, name+"="+endpoint) },
		Now:      func() time.Time { return b.now },
	})
	b.tracker.SetContexts(contexts.Rules{
		"from-pstn":     contexts.External,
		"from-trunk-de": contexts.External,
		"from-trunk-1":  contexts.External,
		"from-internal": contexts.Internal,
		"sales":         contexts.Internal,
		"door":          contexts.Exclude,
	})
	return b
}

// event sends "Name key=value ..." one second after the previous event.
func (b *bench) event(s string) {
	fields := strings.Fields(s)
	m := ami.Message{"event": fields[0]}
	for _, f := range fields[1:] {
		k, v, _ := strings.Cut(f, "=")
		m[strings.ToLower(k)] = v
	}
	b.now = b.now.Add(time.Second)
	b.tracker.Handle(m)
}

func (b *bench) play(script string) {
	for _, line := range strings.Split(strings.TrimSpace(script), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			b.event(line)
		}
	}
}

func (b *bench) one() Call {
	b.Helper()
	if len(b.done) != 1 {
		b.Fatalf("want 1 call, got %d: %+v", len(b.done), b.done)
	}
	if len(b.tracker.calls) != 0 || len(b.tracker.channels) != 0 {
		b.Fatalf("state left behind: %v %v", b.tracker.calls, b.tracker.channels)
	}
	return b.done[0]
}

func (b *bench) none() {
	b.Helper()
	if len(b.done) != 0 {
		b.Fatalf("want no calls, got %+v", b.done)
	}
	if len(b.tracker.calls) != 0 || len(b.tracker.channels) != 0 {
		b.Fatalf("state left behind: %v %v", b.tracker.calls, b.tracker.channels)
	}
}

func (b *bench) check(got Call, direction, status, number, extension string) {
	b.Helper()
	if got.Direction != direction || got.Status != status || got.Number != number || got.Extension != extension {
		b.Errorf("got %+v, want %s %s number=%s extension=%s", got, direction, status, number, extension)
	}
	if (got.Status == Answered) != (got.AnsweredAt != nil) {
		b.Errorf("status %s with answered_at %v", got.Status, got.AnsweredAt)
	}
}

const inboundStart = `
	Newchannel Uniqueid=1.1 Linkedid=1.1 Channel=PJSIP/trunk-00000001 Context=from-pstn CallerIDNum=87010000001 Exten=77270000000
	Newchannel Uniqueid=1.2 Linkedid=1.1 Channel=PJSIP/100-00000002 Context=from-internal
`

func TestInboundAnswered(t *testing.T) {
	b := newBench(t)
	b.play(inboundStart + `
		DialBegin Uniqueid=1.1 Linkedid=1.1 DestUniqueid=1.2 DestChannel=PJSIP/100-00000002
		DialEnd Uniqueid=1.1 Linkedid=1.1 DestUniqueid=1.2 DestChannel=PJSIP/100-00000002 DialStatus=ANSWER
		VarSet Uniqueid=1.1 Linkedid=1.1 Variable=MIXMONITOR_FILENAME Value=/rec/in.wav
		Hangup Uniqueid=1.2 Linkedid=1.1
		Hangup Uniqueid=1.1 Linkedid=1.1`)
	c := b.one()
	b.check(c, Inbound, Answered, "87010000001", "100")
	if c.ID != "1.1" || c.Line != "77270000000" || c.Context != "from-pstn" || c.Recording != "/rec/in.wav" {
		t.Errorf("got %+v", c)
	}
	if !c.StartedAt.Equal(start.Add(time.Second)) || !c.AnsweredAt.Equal(start.Add(4*time.Second)) ||
		!c.EndedAt.Equal(start.Add(7*time.Second)) {
		t.Errorf("times %v %v %v", c.StartedAt, c.AnsweredAt, c.EndedAt)
	}
}

func TestInboundNotAnswered(t *testing.T) {
	for status, want := range map[string]string{
		"NOANSWER": NoAnswer, "CANCEL": NoAnswer, "BUSY": Busy, "CHANUNAVAIL": NoAnswer,
	} {
		b := newBench(t)
		b.play(inboundStart + `
			VarSet Uniqueid=1.1 Linkedid=1.1 Variable=MIXMONITOR_FILENAME Value=/rec/in.wav
			DialEnd Uniqueid=1.1 Linkedid=1.1 DestUniqueid=1.2 DestChannel=PJSIP/100-00000002 DialStatus=` + status + `
			Hangup Uniqueid=1.2 Linkedid=1.1
			Hangup Uniqueid=1.1 Linkedid=1.1`)
		c := b.one()
		b.check(c, Inbound, want, "87010000001", "100")
		if c.Recording != "" {
			t.Errorf("%s: a call nobody answered has a recording", status)
		}
	}
}

func TestInboundInMenuOnly(t *testing.T) {
	b := newBench(t)
	b.play(`
		Newchannel Uniqueid=1.1 Linkedid=1.1 Channel=PJSIP/trunk-00000001 Context=from-pstn CallerIDNum=anonymous Exten=s
		Hangup Uniqueid=1.1 Linkedid=1.1`)
	c := b.one()
	b.check(c, Inbound, NoAnswer, "", "")
	if c.Line != "" {
		t.Errorf("line %q", c.Line)
	}
}

func TestRingGroup(t *testing.T) {
	b := newBench(t)
	b.play(inboundStart + `
		Newchannel Uniqueid=1.3 Linkedid=1.1 Channel=PJSIP/101-00000003 Context=from-internal
		Newchannel Uniqueid=1.4 Linkedid=1.1 Channel=PJSIP/102-00000004 Context=from-internal
		DialEnd Uniqueid=1.1 Linkedid=1.1 DestUniqueid=1.4 DestChannel=PJSIP/102-00000004 DialStatus=BUSY
		DialEnd Uniqueid=1.1 Linkedid=1.1 DestUniqueid=1.3 DestChannel=PJSIP/101-00000003 DialStatus=ANSWER
		DialEnd Uniqueid=1.1 Linkedid=1.1 DestUniqueid=1.2 DestChannel=PJSIP/100-00000002 DialStatus=CANCEL
		Hangup Uniqueid=1.2 Linkedid=1.1
		Hangup Uniqueid=1.4 Linkedid=1.1
		Hangup Uniqueid=1.3 Linkedid=1.1
		Hangup Uniqueid=1.1 Linkedid=1.1`)
	b.check(b.one(), Inbound, Answered, "87010000001", "101")
}

// A queue calls its members through Local channels.
func TestQueue(t *testing.T) {
	b := newBench(t)
	b.play(`
		Newchannel Uniqueid=1.1 Linkedid=1.1 Channel=PJSIP/trunk-00000001 Context=from-pstn CallerIDNum=87010000001 Exten=77270000000
		Newchannel Uniqueid=1.2 Linkedid=1.1 Channel=Local/100@from-queue-00000001;1 Context=from-queue
		Newchannel Uniqueid=1.3 Linkedid=1.1 Channel=Local/100@from-queue-00000001;2 Context=from-queue
		Newchannel Uniqueid=1.4 Linkedid=1.1 Channel=PJSIP/webrtc-100-00000002 Context=from-internal
		DialEnd Uniqueid=1.3 Linkedid=1.1 DestUniqueid=1.4 DestChannel=PJSIP/webrtc-100-00000002 DialStatus=ANSWER
		DialEnd Uniqueid=1.1 Linkedid=1.1 DestUniqueid=1.2 DestChannel=Local/100@from-queue-00000001;1 DialStatus=ANSWER
		Hangup Uniqueid=1.2 Linkedid=1.1
		Hangup Uniqueid=1.3 Linkedid=1.1
		Hangup Uniqueid=1.1 Linkedid=1.1
		Hangup Uniqueid=1.4 Linkedid=1.1`)
	b.check(b.one(), Inbound, Answered, "87010000001", "webrtc-100")
}

func TestBlindTransferOfInbound(t *testing.T) {
	b := newBench(t)
	b.play(inboundStart + `
		DialEnd Uniqueid=1.1 Linkedid=1.1 DestUniqueid=1.2 DestChannel=PJSIP/100-00000002 DialStatus=ANSWER
		Hangup Uniqueid=1.2 Linkedid=1.1
		Newchannel Uniqueid=1.3 Linkedid=1.1 Channel=PJSIP/101-00000003 Context=from-internal
		DialEnd Uniqueid=1.1 Linkedid=1.1 DestUniqueid=1.3 DestChannel=PJSIP/101-00000003 DialStatus=ANSWER
		Hangup Uniqueid=1.3 Linkedid=1.1
		Hangup Uniqueid=1.1 Linkedid=1.1`)
	c := b.one()
	b.check(c, Inbound, Answered, "87010000001", "101")
	if !c.AnsweredAt.Equal(start.Add(3 * time.Second)) {
		t.Errorf("answered at %v: the first answer counts", c.AnsweredAt)
	}
}

// A phone or a voice bot answers and hands the call over to a queue whose member is a mobile behind a trunk.
func TestTransferToMobileInQueue(t *testing.T) {
	b := newBench(t)
	b.play(inboundStart + `
		DialEnd Uniqueid=1.1 Linkedid=1.1 DestUniqueid=1.2 DestChannel=PJSIP/100-00000002 DialStatus=ANSWER
		Hangup Uniqueid=1.2 Linkedid=1.1
		Newchannel Uniqueid=1.3 Linkedid=1.1 Channel=Local/77010000002@queue-mobile-00000001;1 Context=queue-mobile
		Newchannel Uniqueid=1.4 Linkedid=1.1 Channel=Local/77010000002@queue-mobile-00000001;2 Context=queue-mobile
		Newchannel Uniqueid=1.5 Linkedid=1.1 Channel=PJSIP/trunk-00000003 Context=from-pstn
		DialEnd Uniqueid=1.4 Linkedid=1.1 DestUniqueid=1.5 DestChannel=PJSIP/trunk-00000003 DialStatus=ANSWER
		DialEnd Uniqueid=1.1 Linkedid=1.1 DestUniqueid=1.3 DestChannel=Local/77010000002@queue-mobile-00000001;1 DialStatus=ANSWER
		Hangup Uniqueid=1.5 Linkedid=1.1
		Hangup Uniqueid=1.4 Linkedid=1.1
		Hangup Uniqueid=1.3 Linkedid=1.1
		Hangup Uniqueid=1.1 Linkedid=1.1`)
	b.check(b.one(), Inbound, Answered, "87010000001", "77010000002")
}

func TestForwardToMobile(t *testing.T) {
	b := newBench(t)
	b.play(inboundStart + `
		Hangup Uniqueid=1.2 Linkedid=1.1
		Newchannel Uniqueid=1.3 Linkedid=1.1 Channel=PJSIP/trunk-00000003 Context=from-pstn
		DialEnd Uniqueid=1.1 Linkedid=1.1 DestUniqueid=1.3 DestChannel=PJSIP/trunk-00000003 DialStatus=ANSWER
		Hangup Uniqueid=1.1 Linkedid=1.1
		Hangup Uniqueid=1.3 Linkedid=1.1`)
	b.check(b.one(), Inbound, Answered, "87010000001", "100")
}

func TestVoicemail(t *testing.T) {
	script := inboundStart + `
		DialEnd Uniqueid=1.1 Linkedid=1.1 DestUniqueid=1.2 DestChannel=PJSIP/100-00000002 DialStatus=NOANSWER
		Hangup Uniqueid=1.2 Linkedid=1.1
		Newexten Uniqueid=1.1 Linkedid=1.1 Application=VoiceMail AppData=105@default,u
		VarSet Uniqueid=1.1 Linkedid=1.1 Variable=VM_MESSAGEFILE Value=/vm/105/INBOX/msg0000
		Hangup Uniqueid=1.1 Linkedid=1.1`
	b := newBench(t)
	b.play(script)
	c := b.one()
	b.check(c, Inbound, Voicemail, "87010000001", "105")
	if c.Recording != "/vm/105/INBOX/msg0000.wav" {
		t.Errorf("recording %q", c.Recording)
	}
}

const outboundStart = `
	Newchannel Uniqueid=2.1 Linkedid=2.1 Channel=PJSIP/100-00000001 Context=from-internal CallerIDNum=100 Exten=87010000001
	Newchannel Uniqueid=2.2 Linkedid=2.1 Channel=PJSIP/trunk-00000002 Context=from-pstn
`

func TestOutbound(t *testing.T) {
	for status, want := range map[string]string{
		"ANSWER": Answered, "NOANSWER": NoAnswer, "CANCEL": NoAnswer, "BUSY": Busy, "CHANUNAVAIL": Failed, "CONGESTION": Failed,
	} {
		b := newBench(t)
		b.play(outboundStart + `
			DialEnd Uniqueid=2.1 Linkedid=2.1 DestUniqueid=2.2 DestChannel=PJSIP/trunk-00000002 DialStatus=` + status + `
			Hangup Uniqueid=2.2 Linkedid=2.1
			Hangup Uniqueid=2.1 Linkedid=2.1`)
		b.check(b.one(), Outbound, want, "87010000001", "100")
	}
}

func TestOutboundSecondTrunk(t *testing.T) {
	b := newBench(t)
	b.play(outboundStart + `
		DialEnd Uniqueid=2.1 Linkedid=2.1 DestUniqueid=2.2 DestChannel=PJSIP/trunk-00000002 DialStatus=CONGESTION
		Hangup Uniqueid=2.2 Linkedid=2.1
		Newchannel Uniqueid=2.3 Linkedid=2.1 Channel=PJSIP/de-00000003 Context=from-trunk-de
		DialEnd Uniqueid=2.1 Linkedid=2.1 DestUniqueid=2.3 DestChannel=PJSIP/de-00000003 DialStatus=ANSWER
		Hangup Uniqueid=2.3 Linkedid=2.1
		Hangup Uniqueid=2.1 Linkedid=2.1`)
	c := b.one()
	b.check(c, Outbound, Answered, "87010000001", "100")
	if c.Context != "from-trunk-de" {
		t.Errorf("context %s, want the one of the last trunk", c.Context)
	}
}

// The employee hands the client over to a colleague and hangs up: the call goes on and is still reported.
func TestOutboundTransferredToColleague(t *testing.T) {
	b := newBench(t)
	b.play(outboundStart + `
		DialEnd Uniqueid=2.1 Linkedid=2.1 DestUniqueid=2.2 DestChannel=PJSIP/trunk-00000002 DialStatus=ANSWER
		Newchannel Uniqueid=2.3 Linkedid=2.1 Channel=PJSIP/101-00000003 Context=from-internal
		Hangup Uniqueid=2.1 Linkedid=2.1`)
	if len(b.done) != 0 {
		t.Fatal("the client is still on the line")
	}
	b.play(`
		DialEnd Uniqueid=2.2 Linkedid=2.1 DestUniqueid=2.3 DestChannel=PJSIP/101-00000003 DialStatus=ANSWER
		Hangup Uniqueid=2.3 Linkedid=2.1
		Hangup Uniqueid=2.2 Linkedid=2.1`)
	c := b.one()
	b.check(c, Outbound, Answered, "87010000001", "100")
	if !c.EndedAt.Equal(b.now) {
		t.Errorf("ended at %v, want %v", c.EndedAt, b.now)
	}
}

func TestInternalCallsAreNotReported(t *testing.T) {
	for name, script := range map[string]string{
		"phone to phone": `
			Newchannel Uniqueid=3.1 Linkedid=3.1 Channel=PJSIP/100-00000001 Context=from-internal CallerIDNum=100 Exten=101
			Newchannel Uniqueid=3.2 Linkedid=3.1 Channel=PJSIP/101-00000002 Context=from-internal
			DialEnd Uniqueid=3.1 Linkedid=3.1 DestUniqueid=3.2 DestChannel=PJSIP/101-00000002 DialStatus=ANSWER
			Hangup Uniqueid=3.2 Linkedid=3.1
			Hangup Uniqueid=3.1 Linkedid=3.1`,
		"service code": `
			Newchannel Uniqueid=3.1 Linkedid=3.1 Channel=PJSIP/100-00000001 Context=from-internal CallerIDNum=100 Exten=*97
			Hangup Uniqueid=3.1 Linkedid=3.1`,
		"queue": `
			Newchannel Uniqueid=3.1 Linkedid=3.1 Channel=PJSIP/100-00000001 Context=from-internal CallerIDNum=100 Exten=600
			Newchannel Uniqueid=3.2 Linkedid=3.1 Channel=Local/101@from-queue-00000001;1 Context=from-queue
			Newchannel Uniqueid=3.3 Linkedid=3.1 Channel=Local/101@from-queue-00000001;2 Context=from-queue
			Hangup Uniqueid=3.2 Linkedid=3.1
			Hangup Uniqueid=3.3 Linkedid=3.1
			Hangup Uniqueid=3.1 Linkedid=3.1`,
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			b.play(script)
			b.none()
		})
	}
}

func TestSeenContexts(t *testing.T) {
	b := newBench(t)
	b.play(inboundStart + `
		Newchannel Uniqueid=1.3 Linkedid=1.1 Channel=Local/100@from-queue-00000003;1 Context=from-queue
		Newchannel Uniqueid=5.1 Linkedid=5.1 Channel=DAHDI/1-1 Context=from-analog
		Newchannel Uniqueid=6.1 Linkedid=6.1 Channel=PJSIP/101-00000004 Context=from-internal`)
	if got := strings.Join(b.seen, " "); got != "from-pstn=trunk from-internal=100 from-analog=1" {
		t.Errorf("got %s", got)
	}
}

func TestExcludedAndUnknownContexts(t *testing.T) {
	for name, script := range map[string]string{
		"excluded first": `
			Newchannel Uniqueid=4.1 Linkedid=4.1 Channel=PJSIP/door-00000001 Context=door CallerIDNum=700 Exten=100
			Newchannel Uniqueid=4.2 Linkedid=4.1 Channel=PJSIP/100-00000002 Context=from-internal
			Hangup Uniqueid=4.2 Linkedid=4.1
			Hangup Uniqueid=4.1 Linkedid=4.1`,
		"excluded later": inboundStart + `
			Newchannel Uniqueid=1.3 Linkedid=1.1 Channel=PJSIP/door-00000003 Context=door
			Hangup Uniqueid=1.2 Linkedid=1.1
			Hangup Uniqueid=1.3 Linkedid=1.1
			Hangup Uniqueid=1.1 Linkedid=1.1`,
		"unknown first": `
			Newchannel Uniqueid=4.1 Linkedid=4.1 Channel=PJSIP/x-00000001 Context=other CallerIDNum=700 Exten=100
			Newchannel Uniqueid=4.2 Linkedid=4.1 Channel=PJSIP/100-00000002 Context=from-internal
			Hangup Uniqueid=4.1 Linkedid=4.1`,
		"began before the agent": `
			Newchannel Uniqueid=4.2 Linkedid=4.1 Channel=PJSIP/100-00000002 Context=from-internal CallerIDNum=100
			Hangup Uniqueid=4.2 Linkedid=4.1`,
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			b.play(script)
			b.none()
		})
	}
}

// An unlisted trunk context still counts as the client's side, as in the connector.
func TestOutboundThroughUnlistedTrunk(t *testing.T) {
	b := newBench(t)
	b.play(strings.ReplaceAll(outboundStart, "from-pstn", "other-trunk") + `
		DialEnd Uniqueid=2.1 Linkedid=2.1 DestUniqueid=2.2 DestChannel=PJSIP/trunk-00000002 DialStatus=ANSWER
		Hangup Uniqueid=2.2 Linkedid=2.1
		Hangup Uniqueid=2.1 Linkedid=2.1`)
	b.check(b.one(), Outbound, Answered, "87010000001", "100")
}

// A call placed by another program through Local/<extension>.
func TestOriginateThroughLocal(t *testing.T) {
	b := newBench(t)
	b.play(`
		Newchannel Uniqueid=5.1 Linkedid=5.1 Channel=Local/100@from-internal-00000001;1 Context=from-internal CallerIDNum=87010000001 Exten=100
		Newchannel Uniqueid=5.2 Linkedid=5.1 Channel=Local/100@from-internal-00000001;2 Context=from-internal Exten=100
		Newchannel Uniqueid=5.3 Linkedid=5.1 Channel=PJSIP/100-00000001 Context=from-internal
		DialEnd Uniqueid=5.2 Linkedid=5.1 DestUniqueid=5.3 DestChannel=PJSIP/100-00000001 DialStatus=ANSWER
		Newchannel Uniqueid=5.4 Linkedid=5.1 Channel=PJSIP/trunk-00000002 Context=from-pstn
		DialBegin Uniqueid=5.1 Linkedid=5.1 DestUniqueid=5.4 DestChannel=PJSIP/trunk-00000002 DestCallerIDNum=87010000001
		DialEnd Uniqueid=5.1 Linkedid=5.1 DestUniqueid=5.4 DestChannel=PJSIP/trunk-00000002 DialStatus=NOANSWER
		Hangup Uniqueid=5.4 Linkedid=5.1
		Hangup Uniqueid=5.1 Linkedid=5.1
		Hangup Uniqueid=5.2 Linkedid=5.1
		Hangup Uniqueid=5.3 Linkedid=5.1`)
	b.check(b.one(), Outbound, NoAnswer, "87010000001", "100")
}

// replay feeds a recorded AMI session.
func (b *bench) replay(path string) {
	b.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	for _, block := range strings.Split(strings.TrimSpace(string(data)), "\n\n") {
		m := ami.Message{}
		for _, line := range strings.Split(block, "\n") {
			k, v, _ := strings.Cut(line, ": ")
			m[strings.ToLower(k)] = v
		}
		b.now = b.now.Add(time.Second)
		b.tracker.Handle(m)
	}
}

// Recorded on a FreePBX with Asterisk 22: Bitrix24 click-to-call, the client's phone rang and was not answered.
func TestRecordedFreePBX(t *testing.T) {
	b := newBench(t)
	b.replay("testdata/freepbx-originate.txt")
	b.check(b.one(), Outbound, NoAnswer, "+77010000001", "999")
}

// Recorded on Asterisk 24 with SIP phones and a SIP provider: these calls ran at the same time, together with a call
// to a colleague, to a queue and to a service code from extension 100, which must not be reported.
func TestRecordedAsterisk(t *testing.T) {
	b := newBench(t)
	b.replay("testdata/asterisk24-lab.txt")
	type result struct{ status, extension string }
	got := map[string]result{}
	for _, c := range b.done {
		key := "to " + c.Number
		if c.Direction == Inbound {
			key = "in " + c.Line
			if c.Number != "87010000001" {
				t.Errorf("%s: number %q", key, c.Number)
			}
		}
		if _, repeated := got[key]; repeated {
			t.Errorf("%s is reported twice", key)
		}
		got[key] = result{c.Status, c.Extension}
	}
	want := map[string]result{
		"in 1000": {Answered, "100"},  // one phone
		"in 1001": {NoAnswer, "101"},  // nobody picks up
		"in 1002": {Busy, "102"},      // busy phone
		"in 1003": {Answered, "103"},  // group of three phones
		"in 1004": {Answered, "103"},  // queue
		"in 1005": {Voicemail, "105"}, // voicemail
		"in 1006": {Answered, ""},     // forwarded to a mobile
		"in 1007": {NoAnswer, ""},     // hung up in the menu
		"in 1008": {NoAnswer, ""},     // the phone is offline
		"in 1009": {Answered, "103"},  // blind transfer
		"in 1010": {Answered, "103"},  // attended transfer

		"to 87010000001": {Answered, "100"},
		"to 87010000002": {Busy, "100"},
		"to 87010000003": {NoAnswer, "100"},
		"to 87010000004": {Failed, "100"},
		"to 87010000100": {Answered, "100"}, // then transferred to a colleague
		"to 87010000101": {Answered, "100"}, // Originate to PJSIP/100
		"to 87010000102": {Answered, "100"}, // Originate to Local/100@from-internal/n
		"to 87010000103": {Answered, "100"}, // the same without /n
	}
	if !maps.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	if len(b.tracker.calls) != 0 || len(b.tracker.channels) != 0 {
		t.Errorf("state left behind: %v", b.tracker.calls)
	}
}

func TestRestartAndMissedHangup(t *testing.T) {
	b := newBench(t)
	b.play(inboundStart + `
		DialEnd Uniqueid=1.1 Linkedid=1.1 DestUniqueid=1.2 DestChannel=PJSIP/100-00000002 DialStatus=ANSWER`)
	next := newBench(t)
	next.tracker.Restore(b.tracker.Save())
	if n := len(next.tracker.Channels()); n != 2 {
		t.Fatalf("restored %d channels", n)
	}
	ended := start.Add(time.Minute)
	next.tracker.Gone("1.2", ended)
	next.tracker.Gone("1.1", ended)
	next.tracker.Gone("1.1", ended)
	c := next.one()
	next.check(c, Inbound, Answered, "87010000001", "100")
	if !c.EndedAt.Equal(ended) {
		t.Errorf("ended at %v", c.EndedAt)
	}
}

func TestExpire(t *testing.T) {
	b := newBench(t)
	b.play(inboundStart)
	b.tracker.Expire(start)
	if len(b.tracker.calls) != 1 {
		t.Fatal("a fresh call expired")
	}
	b.tracker.Expire(start.Add(time.Hour))
	b.none()
}

func TestExtension(t *testing.T) {
	for channel, want := range map[string]string{
		"PJSIP/100-0000001a": "100", "SIP/office-phone-0000001a": "office-phone", "Local/100@from-queue-0000001a;2": "100",
		"IAX2/100-1234": "100", "PJSIP/100": "100", "": "", "none": "",
	} {
		if got := extension(channel); got != want {
			t.Errorf("extension(%q) = %q, want %q", channel, got, want)
		}
	}
}
