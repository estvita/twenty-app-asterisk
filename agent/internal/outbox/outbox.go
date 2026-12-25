// Package outbox keeps finished calls and their recordings on disk until Twenty accepts them.
package outbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"time"

	"github.com/estvita/twenty-app-asterisk/agent/internal/calls"
	"github.com/estvita/twenty-app-asterisk/agent/internal/files"
)

const (
	minRetry = 5 * time.Second
	maxRetry = 5 * time.Minute
	// Errors of single calls that stop a pass: more of them in a row mean that the server itself is failing.
	maxErrorsInRow = 3
	// A call that could not be delivered for this long is set aside.
	maxAge = 7 * 24 * time.Hour
)

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// refusal is an error that may concern one call only.
type refusal interface {
	error
	// Rejected means that sending again will not help.
	Rejected() bool
	// OneCall means that the next call is worth trying.
	OneCall() bool
}

type Outbox struct {
	what          string
	queue, failed string
	send          func(context.Context, calls.Call) error
	log           *slog.Logger
	wake          chan struct{}
	// last is where a pass was stopped by errors. The next one begins after it, so that the calls that fail do not
	// hold up the others.
	last string
}

// Open prepares the queue in dir. The log names its items with the word what.
func Open(dir, what string, send func(context.Context, calls.Call) error, log *slog.Logger) (*Outbox, error) {
	o := &Outbox{what: what, queue: filepath.Join(dir, "queue"), failed: filepath.Join(dir, "failed"), send: send,
		log: log, wake: make(chan struct{}, 1)}
	// The files hold clients' phone numbers.
	for _, d := range []string{o.queue, o.failed} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
	}
	return o, nil
}

// Put saves a call and wakes the sender.
func (o *Outbox) Put(call calls.Call) error {
	name := fmt.Sprintf("%d-%s.json", call.EndedAt.UnixMilli(), unsafeName.ReplaceAllString(call.ID, "_"))
	if err := files.WriteJSON(filepath.Join(o.queue, name), call); err != nil {
		return err
	}
	select {
	case o.wake <- struct{}{}:
	default:
	}
	return nil
}

// Run sends the queue until ctx is done.
func (o *Outbox) Run(ctx context.Context) {
	retry := minRetry
	for {
		left, available := o.pass(ctx)
		var timer <-chan time.Time
		if left {
			timer = time.After(retry)
			retry = min(retry*2, maxRetry)
		} else {
			retry = minRetry
		}
		// While Twenty is not available a new call would only fail as well, so it waits for the timer.
		wake := o.wake
		if !available {
			wake = nil
		}
		select {
		case <-ctx.Done():
			return
		case <-timer:
		case <-wake:
		}
	}
}

// pass tries each queued call once, oldest first unless the last pass was stopped. It reports whether any is left and whether Twenty was available to
// the end of the pass.
func (o *Outbox) pass(ctx context.Context) (left, available bool) {
	names, err := filepath.Glob(filepath.Join(o.queue, "*.json"))
	if err != nil {
		o.log.Error("cannot read the queue", "error", err)
		return true, false
	}
	sort.Strings(names)
	next, _ := slices.BinarySearch(names, o.last+"\x00")
	names = slices.Concat(names[next:], names[:next])
	o.last = ""
	errorsInRow := 0
	for _, name := range names {
		if ctx.Err() != nil {
			return true, false
		}
		var call calls.Call
		if err := files.ReadJSON(name, &call); err != nil {
			o.log.Error("a queued "+o.what+" cannot be read", "file", filepath.Base(name), "error", err)
			left = !o.setAside(name) || left
			continue
		}
		err := o.send(ctx, call)
		if err == nil {
			errorsInRow = 0
			if err := os.Remove(name); err != nil {
				o.log.Error("a sent "+o.what+" stays in the queue", "call", call.ID, "error", err)
				left = true
				continue
			}
			o.log.Info(o.what+" sent", "call", call.ID, "direction", call.Direction, "status", call.Status)
			continue
		}
		if ctx.Err() != nil {
			return true, false
		}
		var refused refusal
		oneCall := errors.As(err, &refused) && refused.OneCall()
		if (oneCall && refused.Rejected()) || time.Since(call.EndedAt) > maxAge {
			o.log.Error(o.what+" not accepted, moved to failed", "call", call.ID, "error", err)
			left = !o.setAside(name) || left
			continue
		}
		o.log.Warn(o.what+" not sent, will retry", "call", call.ID, "error", err)
		left = true
		errorsInRow++
		if !oneCall || errorsInRow >= maxErrorsInRow {
			o.last = name
			return true, false
		}
	}
	return left, true
}

func (o *Outbox) setAside(name string) bool {
	if err := os.Rename(name, filepath.Join(o.failed, filepath.Base(name))); err != nil {
		o.log.Error("cannot move a "+o.what+" to failed", "file", filepath.Base(name), "error", err)
		return false
	}
	return true
}
