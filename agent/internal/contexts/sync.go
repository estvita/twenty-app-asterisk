package contexts

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"sync"
	"time"

	"github.com/estvita/twenty-app-asterisk/agent/internal/ami"
	"github.com/estvita/twenty-app-asterisk/agent/internal/files"
)

// Problems that the settings page explains to the administrator.
const (
	Disconnected = "DISCONNECTED"
	Forbidden    = "FORBIDDEN"
	Failed       = "FAILED"
)

const discoverTimeout = 45 * time.Second

// Report goes to the app at every check. Found is set only when there is something new to tell.
type Report struct {
	Found *FoundList `json:"found,omitempty"`
}

type FoundList struct {
	Contexts []Found `json:"contexts"`
	Problem  string  `json:"problem,omitempty"`
	// Request is the press of the Sync button that this list answers.
	Request string `json:"request,omitempty"`
}

// Answer is what the app returns.
type Answer struct {
	Contexts Rules `json:"contexts"`
	// Request identifies the last press of the Sync button.
	Request string `json:"request"`
}

type Client interface {
	Sync(context.Context, Report) (Answer, error)
}

// Syncer brings the rules from Twenty and sends the found contexts there.
type Syncer struct {
	Client Client
	Every  time.Duration
	// File keeps the rules for a start without Twenty; empty means that they are not kept.
	File  string
	Log   *slog.Logger
	Apply func(Rules)

	mu       sync.Mutex
	asterisk Asterisk
	seen     map[string][]string
	scan     bool
	changed  bool
	wake     chan struct{}

	rules     Rules
	lastError string
}

// Start reads the kept rules. It goes before all other methods.
func (s *Syncer) Start() {
	s.seen, s.wake = map[string][]string{}, make(chan struct{}, 1)
	if s.File == "" {
		return
	}
	var kept Rules
	if err := files.ReadJSON(s.File, &kept); err == nil {
		s.rules = kept
		s.Apply(kept)
	} else if !errors.Is(err, fs.ErrNotExist) {
		s.Log.Error("the kept contexts cannot be read", "error", err)
	}
}

// Connected starts a search for contexts over a new connection.
func (s *Syncer) Connected(asterisk Asterisk) {
	s.update(func() { s.asterisk, s.scan = asterisk, true })
}

// Lost tells that the connection is over.
func (s *Syncer) Lost() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asterisk = nil
}

// Seen adds a context that a call uses. Phones and trunks of other drivers, such as DAHDI, are found only this way.
func (s *Syncer) Seen(name, endpoint string) {
	s.update(func() { s.seen[name], s.changed = []string{endpoint}, true })
}

func (s *Syncer) update(change func()) {
	s.mu.Lock()
	change()
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run exchanges the contexts with Twenty until ctx is done.
func (s *Syncer) Run(ctx context.Context) {
	var endpoints map[string][]string
	problem, request := "", ""
	for ctx.Err() == nil {
		s.mu.Lock()
		asterisk, scan := s.asterisk, s.scan
		s.scan = false
		s.mu.Unlock()
		if scan {
			var found map[string][]string
			// After a failure the previous list is still the best one.
			if found, problem = s.discover(ctx, asterisk); problem == "" {
				endpoints = found
			}
		}

		s.mu.Lock()
		changed := s.changed || scan
		s.changed = false
		report := Report{}
		if changed {
			report.Found = &FoundList{merge(endpoints, s.seen), problem, request}
		}
		s.mu.Unlock()

		answer, err := s.Client.Sync(ctx, report)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			s.mu.Lock()
			s.changed = s.changed || changed
			s.mu.Unlock()
			// The same error every time would fill the log.
			if err.Error() != s.lastError {
				s.Log.Warn("contexts are not synchronized with Twenty, will retry", "error", err)
			}
			s.lastError = err.Error()
		} else {
			s.lastError = ""
			s.accept(answer.Contexts)
			if answer.Request != request {
				request = answer.Request
				s.mu.Lock()
				s.scan = true
				s.mu.Unlock()
				continue
			}
		}

		select {
		case <-ctx.Done():
		case <-time.After(s.Every):
		case <-s.wake:
		}
	}
}

func (s *Syncer) discover(ctx context.Context, asterisk Asterisk) (map[string][]string, string) {
	if asterisk == nil {
		return nil, Disconnected
	}
	ctx, cancel := context.WithTimeout(ctx, discoverTimeout)
	defer cancel()
	found, err := Discover(ctx, asterisk)
	if err == nil {
		s.Log.Info("contexts of phones and trunks found", "contexts", len(found))
		return found, ""
	}
	var refused *ami.ResponseError
	switch {
	case errors.As(err, &refused) && refused.Forbidden():
		s.Log.Warn(`Asterisk does not list its phones and trunks; give the AMI user the "system" write class`)
		return nil, Forbidden
	case errors.Is(err, ami.ErrClosed):
		return nil, Disconnected
	}
	s.Log.Warn("contexts of phones and trunks are not found", "error", err)
	return nil, Failed
}

func (s *Syncer) accept(rules Rules) {
	if s.rules != nil && maps.Equal(s.rules, rules) {
		return
	}
	s.rules = rules
	s.Apply(rules)
	count := map[Kind]int{}
	for _, kind := range rules {
		count[kind]++
	}
	s.Log.Info("contexts received from Twenty", "external", count[External], "internal", count[Internal],
		"exclude", count[Exclude])
	if count[External] == 0 || count[Internal] == 0 {
		s.Log.Warn("calls are reported once Twenty has an external and an internal context: " +
			"Settings -> Apps -> Asterisk -> Settings")
	}
	if s.File == "" {
		return
	}
	if err := files.WriteJSON(s.File, rules); err != nil {
		s.Log.Error("contexts are not kept for the next start", "error", err)
	}
}
