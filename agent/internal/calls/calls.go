// Package calls turns AMI events into finished calls with clients.
//
// The rules follow the AsterX connector for Bitrix24. A call is all the channels of one Linkedid. Its first channel
// decides the direction: an external context means an incoming call, an internal one an outgoing call. A call that
// never left the PBX and a call that touched an excluded context are not reported. Everything is reported once, when
// the call is over.
package calls

import (
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/estvita/twenty-app-asterisk/agent/internal/ami"
	"github.com/estvita/twenty-app-asterisk/agent/internal/contexts"
)

const (
	Inbound  = "INBOUND"
	Outbound = "OUTBOUND"
)

// The statuses of Twenty's Call object that a finished call can have.
const (
	Answered  = "ANSWERED"
	NoAnswer  = "NO_ANSWER"
	Busy      = "BUSY"
	Voicemail = "VOICEMAIL"
	Failed    = "FAILED"
)

// Call is a finished call with someone outside the PBX.
type Call struct {
	ID        string `json:"id"`
	Direction string `json:"direction"`
	Status    string `json:"status"`
	// Number is the client's number as the PBX has it; empty when the caller hid it.
	Number string `json:"number"`
	// Line is the company number the client called.
	Line string `json:"line,omitempty"`
	// Extension is the employee's extension: who answered, otherwise whose phone rang last.
	Extension string `json:"extension,omitempty"`
	// Context is the one of the client's channel.
	Context    string     `json:"context,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	AnsweredAt *time.Time `json:"answered_at,omitempty"`
	EndedAt    time.Time  `json:"ended_at"`
	// Recording is the path of the recording on the PBX.
	Recording string `json:"recording,omitempty"`
}

// State is a call in progress. It is saved when the agent stops, so a restart does not lose current calls.
type State struct {
	ID        string    `json:"id"`
	Master    string    `json:"master"`
	Outgoing  bool      `json:"outgoing"`
	Number    string    `json:"number"`
	Line      string    `json:"line"`
	Context   string    `json:"context"`
	Caller    string    `json:"caller"`
	StartedAt time.Time `json:"started_at"`

	AnsweredAt *time.Time `json:"answered_at"`
	AnsweredBy string     `json:"answered_by"`
	// AnsweredLeg is the Uniqueid of the channel that AnsweredBy is read from.
	AnsweredLeg string `json:"answered_leg"`
	// ByLocal marks an extension read from a Local channel, which a real phone's channel replaces.
	ByLocal bool   `json:"by_local"`
	Rang    string `json:"rang"`
	Mailbox string `json:"mailbox"`
	Dial    string `json:"dial"`

	Recording string `json:"recording"`
	Message   string `json:"message"`

	// LeftPBX is set once an outgoing call reaches an external channel.
	LeftPBX bool `json:"left_pbx"`
	// Legs are the live channels by Uniqueid; true means the client's side.
	Legs map[string]bool `json:"legs"`
}

// Options of a Tracker.
type Options struct {
	Log *slog.Logger
	// Finished receives each finished call.
	Finished func(Call)
	// Seen receives each context that a phone or a trunk uses, once.
	Seen func(name, endpoint string)
	Now  func() time.Time
}

// Tracker follows the calls in progress.
type Tracker struct {
	opts Options

	mu       sync.Mutex
	calls    map[string]*State
	channels map[string]string // Uniqueid -> call ID
	rules    contexts.Rules
	seen     map[string]bool
}

func NewTracker(opts Options) *Tracker {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Tracker{opts: opts, calls: map[string]*State{}, channels: map[string]string{}, seen: map[string]bool{}}
}

// SetContexts replaces the kinds of the contexts. Calls in progress continue with the new ones.
func (t *Tracker) SetContexts(rules contexts.Rules) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.rules = rules
}

// Handle processes one AMI event.
func (t *Tracker) Handle(m ami.Message) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch m.Get("Event") {
	case "Newchannel":
		t.newChannel(m)
	case "Newexten":
		t.newExten(m)
	case "VarSet":
		t.varSet(m)
	case "MIXMONITORCALL_BEGIN":
		if c := t.find(m); c != nil && m.Get("File") != "" {
			c.Recording = m.Get("File")
		}
	case "DialBegin":
		t.dialBegin(m)
	case "DialEnd":
		t.dialEnd(m)
	case "Hangup":
		t.hangup(m.Get("Uniqueid"), t.opts.Now())
	}
}

// find returns the call of an event. A transfer can move a channel to another Linkedid, so the channel's own call
// goes first.
func (t *Tracker) find(m ami.Message) *State {
	if id, ok := t.channels[m.Get("Uniqueid")]; ok {
		return t.calls[id]
	}
	return t.calls[m.Get("Linkedid")]
}

func (t *Tracker) newChannel(m ami.Message) {
	id, uniqueID, channel, name := m.Get("Linkedid"), m.Get("Uniqueid"), m.Get("Channel"), m.Get("Context")
	if id == "" || uniqueID == "" {
		return
	}
	kind := t.rules[name]
	if name != "" && !t.seen[name] && !isLocal(channel) {
		t.seen[name] = true
		if kind == "" {
			t.opts.Log.Warn("a call uses a context that is not set up in Twenty", "context", name, "channel", channel)
		}
		t.opts.Seen(name, extension(channel))
	}
	c := t.calls[id]
	if c == nil {
		// A later channel of a call that is not reported, or that began before the agent started.
		if uniqueID != id {
			return
		}
		t.firstChannel(m, id, kind)
		return
	}
	if kind == contexts.Exclude {
		t.drop(c, "excluded context "+name)
		return
	}

	client := false
	if c.Outgoing {
		// A Local channel with an unlisted context is only a dialplan step, such as a queue.
		client = kind == contexts.External || (kind == "" && !isLocal(channel))
		if c.Caller == "" && !client && !isLocal(channel) {
			c.Caller = extension(channel)
		}
	} else {
		client = kind == contexts.External
		if ext := extension(channel); !client && (!isLocal(channel) || (c.Rang == "" && isNumber(ext))) {
			c.Rang = ext
		}
	}
	if client && c.Outgoing {
		c.LeftPBX, c.Context = true, name
	}
	c.Legs[uniqueID] = client
	t.channels[uniqueID] = id
}

func (t *Tracker) firstChannel(m ami.Message, id string, kind contexts.Kind) {
	c := &State{ID: id, Master: id, StartedAt: t.opts.Now(), Legs: map[string]bool{}}
	caller, exten := cleanNumber(m.Get("CallerIDNum")), m.Get("Exten")
	switch kind {
	case contexts.External:
		c.Number, c.Context = caller, m.Get("Context")
		if isNumber(exten) {
			c.Line = exten
		}
		c.Legs[id] = true
	case contexts.Internal:
		c.Outgoing = true
		c.Legs[id] = false
		// A call placed by another program (Originate) starts with a Local channel or at "s": the employee's phone
		// and the client's number come with the next events.
		if isLocal(m.Get("Channel")) {
			break
		}
		if isNumber(exten) {
			c.Number = exten
		}
		if c.Caller = caller; c.Caller == "" {
			c.Caller = extension(m.Get("Channel"))
		}
	default:
		return
	}
	t.calls[id] = c
	t.channels[id] = id
}

func (t *Tracker) newExten(m ami.Message) {
	if m.Get("Application") != "VoiceMail" {
		return
	}
	if c := t.find(m); c != nil {
		box, _, _ := strings.Cut(m.Get("AppData"), ",")
		box, _, _ = strings.Cut(box, "&")
		c.Mailbox, _, _ = strings.Cut(box, "@")
	}
}

func (t *Tracker) varSet(m ami.Message) {
	variable, value := m.Get("Variable"), m.Get("Value")
	if value == "" || (variable != "MIXMONITOR_FILENAME" && variable != "VM_MESSAGEFILE") {
		return
	}
	c := t.find(m)
	if c == nil {
		return
	}
	if variable == "MIXMONITOR_FILENAME" {
		c.Recording = value
	} else {
		c.Message = value + ".wav"
	}
}

func (t *Tracker) dialBegin(m ami.Message) {
	c := t.dialing(m)
	if c == nil || !c.Outgoing || c.Number != "" || !c.Legs[m.Get("DestUniqueid")] {
		return
	}
	if number := cleanNumber(m.Get("DestCallerIDNum")); isNumber(number) {
		c.Number = number
	}
}

// dialing returns the call of a dial event. The dial of an Originate has no calling channel: it only says that the
// employee's own phone was picked up.
func (t *Tracker) dialing(m ami.Message) *State {
	if m.Get("Uniqueid") == "" {
		return nil
	}
	return t.find(m)
}

func (t *Tracker) dialEnd(m ami.Message) {
	c := t.dialing(m)
	if c == nil {
		return
	}
	status, dest := m.Get("DialStatus"), m.Get("DestChannel")
	clientLeg := c.Legs[m.Get("DestUniqueid")]
	if status == "ANSWER" && !c.Outgoing && !clientLeg {
		ext, local := extension(dest), isLocal(dest)
		// A phone that has hung up handed the call over, for example to a queue that calls a mobile.
		_, onLine := c.Legs[c.AnsweredLeg]
		if !local || (isNumber(ext) && (c.ByLocal || !onLine)) {
			c.AnsweredBy, c.AnsweredLeg, c.ByLocal = ext, m.Get("DestUniqueid"), local
		}
	}
	if m.Get("Uniqueid") != c.Master || c.AnsweredAt != nil {
		return
	}
	if status == "ANSWER" {
		// An outgoing call is answered when the client answers, not a colleague or a queue on the way.
		if c.Outgoing && !clientLeg && !isLocal(dest) {
			return
		}
		now := t.opts.Now()
		c.AnsweredAt = &now
		return
	}
	// One phone that rang matters more than others that were busy or offline.
	if result := dialResult(status, c.Outgoing); rank(result) > rank(c.Dial) {
		c.Dial = result
	}
}

func dialResult(status string, outgoing bool) string {
	switch status {
	case "BUSY":
		return Busy
	case "CHANUNAVAIL", "CONGESTION", "INVALIDARGS":
		// For a client who calls in, phones that are offline mean a missed call.
		if outgoing {
			return Failed
		}
	}
	return NoAnswer
}

func rank(status string) int {
	switch status {
	case NoAnswer:
		return 3
	case Busy:
		return 2
	case Failed:
		return 1
	}
	return 0
}

func (t *Tracker) hangup(uniqueID string, at time.Time) {
	id, ok := t.channels[uniqueID]
	if !ok {
		return
	}
	delete(t.channels, uniqueID)
	c := t.calls[id]
	delete(c.Legs, uniqueID)
	if _, live := c.Legs[c.Master]; live {
		return
	}
	// The employee may hand an outgoing call over and hang up: it lasts while the client is on the line.
	if c.Outgoing {
		for _, client := range c.Legs {
			if client {
				return
			}
		}
	}
	t.finish(c, at)
}

func (t *Tracker) finish(c *State, at time.Time) {
	if c.Outgoing && !c.LeftPBX {
		t.drop(c, "internal")
		return
	}
	if c.Outgoing && c.Number == "" {
		t.drop(c, "no number was dialed")
		return
	}
	t.forget(c)
	done := Call{
		ID: c.ID, Direction: Inbound, Number: c.Number, Line: c.Line, Context: c.Context,
		StartedAt: c.StartedAt, AnsweredAt: c.AnsweredAt, EndedAt: at,
	}
	switch {
	case c.AnsweredAt != nil:
		done.Status, done.Recording = Answered, c.Recording
	case c.Message != "":
		done.Status, done.Recording = Voicemail, c.Message
	case c.Dial != "":
		done.Status = c.Dial
	default:
		done.Status = NoAnswer
	}
	switch {
	case c.Outgoing:
		done.Direction, done.Extension = Outbound, c.Caller
	case c.AnsweredAt != nil && c.AnsweredBy != "":
		done.Extension = c.AnsweredBy
	case c.AnsweredAt == nil && c.Mailbox != "":
		done.Extension = c.Mailbox
	default:
		done.Extension = c.Rang
	}
	t.opts.Finished(done)
}

func (t *Tracker) drop(c *State, reason string) {
	t.opts.Log.Debug("call not reported", "call", c.ID, "reason", reason)
	t.forget(c)
}

func (t *Tracker) forget(c *State) {
	for uniqueID := range c.Legs {
		delete(t.channels, uniqueID)
	}
	delete(t.calls, c.ID)
}

// Channels returns the Uniqueids of the live channels.
func (t *Tracker) Channels() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	ids := make([]string, 0, len(t.channels))
	for id := range t.channels {
		ids = append(ids, id)
	}
	return ids
}

// Gone ends a channel whose Hangup was missed.
func (t *Tracker) Gone(uniqueID string, at time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.hangup(uniqueID, at)
}

// Expire forgets calls that began before the given time: their Hangup was lost.
func (t *Tracker) Expire(before time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, c := range t.calls {
		if c.StartedAt.Before(before) {
			t.drop(c, "expired")
		}
	}
}

// Save returns the calls in progress.
func (t *Tracker) Save() []*State {
	t.mu.Lock()
	defer t.mu.Unlock()
	states := make([]*State, 0, len(t.calls))
	for _, c := range t.calls {
		states = append(states, c)
	}
	return states
}

// Restore adds the calls that Save returned.
func (t *Tracker) Restore(states []*State) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, c := range states {
		if c == nil || c.ID == "" || c.Legs == nil {
			continue
		}
		t.calls[c.ID] = c
		for uniqueID := range c.Legs {
			t.channels[uniqueID] = c.ID
		}
	}
}

func isLocal(channel string) bool { return strings.HasPrefix(channel, "Local/") }

// extension reads the phone from a channel name: PJSIP/100-0000001a and Local/100@from-queue-0000001a;1 give 100.
func extension(channel string) string {
	_, name, ok := strings.Cut(channel, "/")
	if !ok {
		return ""
	}
	if i := strings.LastIndexByte(name, '-'); i > 0 {
		name = name[:i]
	}
	name, _, _ = strings.Cut(name, "@")
	return name
}

func cleanNumber(number string) string {
	switch strings.ToLower(number) {
	case "<unknown>", "unknown", "anonymous", "restricted", "unavailable", "private":
		return ""
	}
	return number
}

// isNumber tells a dialed number from a dialplan step such as "s", "h" or "recordcheck".
func isNumber(s string) bool {
	digits := 0
	for i, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '+' && i == 0, r == '*', r == '#':
		default:
			return false
		}
	}
	return digits > 0
}
