// Package contexts keeps the meaning of the dialplan contexts, which the administrator chooses in Twenty, and finds the
// contexts of the PBX to choose from.
package contexts

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/estvita/twenty-app-asterisk/agent/internal/ami"
)

// Kind is what a context means for the call log, as in the AsterX connector.
type Kind string

const (
	// External is for channels of clients, usually trunks.
	External Kind = "external"
	// Internal is for channels of employees.
	Internal Kind = "internal"
	// Exclude leaves out every call that touches the context.
	Exclude Kind = "exclude"
)

// Rules are the kinds by context name. A context without a kind is not in the map.
type Rules map[string]Kind

// Found is a context of the PBX with some of the phones and trunks that use it, which help to recognize it.
type Found struct {
	Name      string   `json:"name"`
	Endpoints []string `json:"endpoints"`
	Total     int      `json:"total"`
}

const maxEndpoints = 5

// Asterisk answers AMI queries.
type Asterisk interface {
	Query(ctx context.Context, action string, fields ...string) ([]ami.Message, error)
}

type driver struct{ tech, list, entry, show, key string }

// The two SIP drivers: how to list the phones and trunks and how to ask for the context of one.
var drivers = []driver{
	{"PJSIP", "PJSIPShowEndpoints", "EndpointList", "PJSIPShowEndpoint", "Endpoint"},
	{"SIP", "SIPpeers", "PeerEntry", "SIPshowpeer", "Peer"},
}

// contextOf returns the context of a phone or a trunk. A PJSIP answer has more events, with the password of the phone
// among them: only the context is read.
func (d driver) contextOf(ctx context.Context, asterisk Asterisk, name string) (string, error) {
	details, err := asterisk.Query(ctx, d.show, d.key, name)
	if err != nil {
		return "", err
	}
	for _, detail := range details {
		if used := detail.Get("Context"); used != "" {
			return used, nil
		}
	}
	return "", nil
}

// ErrNoPhone means that no driver knows the phone.
var ErrNoPhone = errors.New("the PBX has no such phone")

// FindPhone returns the channel that rings a phone, such as PJSIP/100, and the context that the phone calls from.
func FindPhone(ctx context.Context, asterisk Asterisk, name string) (channel, used string, err error) {
	missing := ErrNoPhone
	for _, d := range drivers {
		used, err := d.contextOf(ctx, asterisk, name)
		var refused *ami.ResponseError
		switch {
		case errors.As(err, &refused):
			// A driver that is not loaded or does not know the phone is refused as well.
			if refused.Forbidden() {
				missing = err
			}
		case err != nil:
			return "", "", err
		case used != "":
			return d.tech + "/" + name, used, nil
		}
	}
	return "", "", missing
}

// Discover returns the contexts of the phones and trunks, as AsterX does. The dialplan itself is not listed: FreePBX
// has hundreds of service contexts there, which no phone or trunk uses.
func Discover(ctx context.Context, asterisk Asterisk) (map[string][]string, error) {
	found := map[string][]string{}
	var forbidden error
	for _, d := range drivers {
		entries, err := asterisk.Query(ctx, d.list)
		var refused *ami.ResponseError
		if errors.As(err, &refused) {
			// A driver that is not loaded or has no phones is refused as well.
			if refused.Forbidden() {
				forbidden = err
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			name := entry.Get("ObjectName")
			if entry.Get("Event") != d.entry || name == "" {
				continue
			}
			used, err := d.contextOf(ctx, asterisk, name)
			if errors.As(err, &refused) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if used != "" {
				found[used] = append(found[used], name)
			}
		}
	}
	if len(found) == 0 && forbidden != nil {
		return nil, forbidden
	}
	return found, nil
}

// merge lists the contexts of the phones and trunks and the ones seen in calls, by name.
func merge(sources ...map[string][]string) []Found {
	all := map[string][]string{}
	for _, source := range sources {
		for name, endpoints := range source {
			for _, endpoint := range endpoints {
				if !slices.Contains(all[name], endpoint) {
					all[name] = append(all[name], endpoint)
				}
			}
		}
	}
	list := make([]Found, 0, len(all))
	for name, endpoints := range all {
		slices.Sort(endpoints)
		list = append(list, Found{name, endpoints[:min(len(endpoints), maxEndpoints)], len(endpoints)})
	}
	slices.SortFunc(list, func(a, b Found) int { return strings.Compare(a.Name, b.Name) })
	return list
}
