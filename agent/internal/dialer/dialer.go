// Package dialer places the calls that members start in Twenty, the way the AsterX connector does: the phone of the
// employee rings first, and the PBX dials the client once the employee has picked up.
package dialer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/estvita/twenty-app-asterisk/agent/internal/ami"
	"github.com/estvita/twenty-app-asterisk/agent/internal/contexts"
)

// Problem is why there is no call. The app explains each one to the member.
type Problem string

const (
	Disconnected Problem = "DISCONNECTED"
	// Forbidden means that the AMI user lacks a permission.
	Forbidden Problem = "FORBIDDEN"
	NoPhone   Problem = "NO_PHONE"
	// Unavailable means that the phone is busy or offline: Asterisk does not tell which.
	Unavailable Problem = "UNAVAILABLE"
	// Ringing means that the phone still rings for the previous request.
	Ringing Problem = "RINGING"
	Failed  Problem = "FAILED"
)

const (
	queryTimeout = 5 * time.Second
	// ringTimeout is the default of AsterX.
	ringTimeout = 20 * time.Second
	// A phone that is busy or offline is known at once, so a phone that is quiet for this long rings.
	firstAnswer = 2 * time.Second
)

// Asterisk is a connection to the PBX.
type Asterisk interface {
	contexts.Asterisk
	Originate(ctx context.Context, fields ...string) (ami.Message, error)
}

type Dialer struct {
	Log *slog.Logger

	mu       sync.Mutex
	asterisk Asterisk
	ringing  map[string]bool
}

// Connected gives the dialer a new connection; nil means that there is none.
func (d *Dialer) Connected(asterisk Asterisk) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.asterisk = asterisk
}

func (d *Dialer) connection() Asterisk {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.asterisk
}

// Check tells whether the agent could place a call now.
func (d *Dialer) Check(ctx context.Context) Problem {
	asterisk := d.connection()
	if asterisk == nil {
		return Disconnected
	}
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	// Asterisk lists only the actions that the AMI user may use.
	answer, err := asterisk.Query(ctx, "ListCommands")
	if err != nil {
		return d.explain("the permissions of the AMI user are not known", err)
	}
	if answer[0].Get("Originate") == "" ||
		(answer[0].Get("PJSIPShowEndpoint") == "" && answer[0].Get("SIPshowpeer") == "") {
		return Forbidden
	}
	return ""
}

var (
	// An extension becomes a part of a channel name, where / @ and & would lead to another phone.
	extensionPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,80}$`)
	numberPattern    = regexp.MustCompile(`^\+?[0-9]{2,30}$`)
)

// Dial rings the phone of the employee and returns when it rings. An empty problem means success.
func (d *Dialer) Dial(ctx context.Context, extension, number string) Problem {
	if !extensionPattern.MatchString(extension) || !numberPattern.MatchString(number) {
		d.Log.Warn("a call from Twenty is not placed: wrong extension or number", "extension", extension, "number", number)
		return Failed
	}
	d.mu.Lock()
	asterisk, busy := d.asterisk, d.ringing[extension]
	if asterisk != nil && !busy {
		if d.ringing == nil {
			d.ringing = map[string]bool{}
		}
		d.ringing[extension] = true
	}
	d.mu.Unlock()
	if asterisk == nil {
		return Disconnected
	}
	if busy {
		return Ringing
	}

	// The call goes on after the answer to Twenty, so it does not end with the request.
	result := make(chan Problem, 1)
	go func() {
		problem := d.call(context.WithoutCancel(ctx), asterisk, extension, number)
		d.mu.Lock()
		delete(d.ringing, extension)
		d.mu.Unlock()
		result <- problem
	}()
	select {
	case problem := <-result:
		return problem
	case <-time.After(firstAnswer):
		return ""
	}
}

// call lasts until the employee picks up or the phone stops ringing.
func (d *Dialer) call(ctx context.Context, asterisk Asterisk, extension, number string) Problem {
	log := d.Log.With("extension", extension, "number", number)
	query, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	channel, used, err := contexts.FindPhone(query, asterisk, extension)
	if errors.Is(err, contexts.ErrNoPhone) {
		log.Warn("a call from Twenty is not placed: the PBX has no such phone")
		return NoPhone
	}
	if err != nil {
		return d.explain("a call from Twenty is not placed: the phone is not found", err)
	}

	ring, cancelRing := context.WithTimeout(ctx, ringTimeout+queryTimeout)
	defer cancelRing()
	answer, err := asterisk.Originate(ring,
		"Channel", channel, "Context", used, "Exten", number, "Priority", "1",
		"Timeout", strconv.FormatInt(ringTimeout.Milliseconds(), 10),
		// The phone shows the client's number as the name. The number is the employee's own, as if they had dialed by
		// hand: the PBX chooses the outgoing caller ID and the recording rules by it.
		"CallerID", fmt.Sprintf("%q <%s>", number, extension))
	if err != nil {
		return d.explain("a call from Twenty is not placed", err)
	}
	if strings.EqualFold(answer.Get("Response"), "Success") {
		log.Info("a call from Twenty: the employee picked up")
		return ""
	}
	log.Info("a call from Twenty: the employee did not pick up")
	return Unavailable
}

func (d *Dialer) explain(what string, err error) Problem {
	var refused *ami.ResponseError
	switch {
	case errors.As(err, &refused) && refused.Forbidden():
		d.Log.Warn(what + `; give the AMI user the "system" and "originate" write classes`)
		return Forbidden
	case errors.Is(err, ami.ErrClosed):
		return Disconnected
	}
	d.Log.Warn(what, "error", err)
	return Failed
}
