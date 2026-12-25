// Package ami is a small client of the Asterisk Manager Interface: it signs in, delivers events in order and
// reconnects when the connection is lost.
package ami

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"
)

const (
	dialTimeout    = 10 * time.Second
	pingEvery      = 30 * time.Second
	silenceTimeout = 90 * time.Second
	maxBackoff     = 30 * time.Second
	// A refused login is a configuration mistake: retrying often only fills the PBX security log.
	refusedBackoff  = 60 * time.Second
	maxMessageBytes = 1 << 20
	// Only these classes are used; without them Asterisk also sends RTCP, security and other events.
	eventClasses = "call,dialplan,user"
)

// ErrLoginRefused means that Asterisk answered but did not accept the AMI user.
var ErrLoginRefused = errors.New("AMI login refused")

// Message is one AMI message. Keys are case-insensitive; the first value of a repeated key is kept.
type Message map[string]string

func (m Message) Get(key string) string { return m[strings.ToLower(key)] }

// ErrClosed means that the connection ended before the answer.
var ErrClosed = errors.New("the AMI connection is closed")

// ResponseError is a refused action.
type ResponseError struct{ Message string }

func (e *ResponseError) Error() string { return "AMI: " + e.Message }

// Forbidden means that the AMI user has no right to the action.
func (e *ResponseError) Forbidden() bool {
	return strings.Contains(strings.ToLower(e.Message), "permission denied")
}

// Conn sends actions over the current connection.
type Conn struct {
	mu sync.Mutex
	c  net.Conn

	queriesMu sync.Mutex
	queries   map[string]*query
	lastQuery int
	closed    bool
}

// query is an action that waits for its answer.
type query struct {
	// last tells the message that ends the answer.
	last     func(Message) bool
	messages []Message
	err      error
	done     chan struct{}
}

// Send writes one action; fields are key and value pairs.
func (c *Conn) Send(action string, fields ...string) error {
	if len(fields)%2 != 0 {
		return errors.New("ami: odd number of action fields")
	}
	var b strings.Builder
	b.WriteString("Action: " + action + "\r\n")
	for i := 0; i < len(fields); i += 2 {
		// A line break in a value would let it add its own action headers.
		if strings.ContainsAny(fields[i]+fields[i+1], "\r\n") {
			return fmt.Errorf("ami: line break in %s", fields[i])
		}
		b.WriteString(fields[i] + ": " + fields[i+1] + "\r\n")
	}
	b.WriteString("\r\n")
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.c.SetWriteDeadline(time.Now().Add(dialTimeout)); err != nil {
		return err
	}
	_, err := io.WriteString(c.c, b.String())
	return err
}

// Query sends an action and returns its answer: the response and, when the answer is a list, all its events. The
// callbacks of the Client must not call it: the answer comes only after they return.
func (c *Conn) Query(ctx context.Context, action string, fields ...string) ([]Message, error) {
	return c.ask(ctx, endsAnswer, action, fields)
}

// Originate starts a call and waits for what becomes of it, which the event OriginateResponse tells: the answer to the
// action comes earlier and only says that the call is queued.
func (c *Conn) Originate(ctx context.Context, fields ...string) (Message, error) {
	messages, err := c.ask(ctx, func(m Message) bool { return m.Get("Event") == "OriginateResponse" }, "Originate",
		append([]string{"Async", "true"}, fields...))
	if err != nil {
		return nil, err
	}
	return messages[len(messages)-1], nil
}

func endsAnswer(m Message) bool {
	list := strings.ToLower(m.Get("EventList"))
	return (m.Get("Response") != "" && list != "start") || list == "complete" || list == "cancelled"
}

func (c *Conn) ask(ctx context.Context, last func(Message) bool, action string, fields []string) ([]Message, error) {
	q := &query{last: last, done: make(chan struct{})}
	c.queriesMu.Lock()
	if c.closed {
		c.queriesMu.Unlock()
		return nil, ErrClosed
	}
	c.lastQuery++
	id := fmt.Sprintf("query-%d", c.lastQuery)
	c.queries[id] = q
	c.queriesMu.Unlock()
	defer func() {
		c.queriesMu.Lock()
		delete(c.queries, id)
		c.queriesMu.Unlock()
	}()
	if err := c.Send(action, append([]string{"ActionID", id}, fields...)...); err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-q.done:
		return q.messages, q.err
	}
}

// answer gives a message to the query it belongs to.
func (c *Conn) answer(m Message) bool {
	c.queriesMu.Lock()
	defer c.queriesMu.Unlock()
	q := c.queries[m.Get("ActionID")]
	if q == nil {
		// The rest of an answer that nobody waits for any more.
		return strings.HasPrefix(m.Get("ActionID"), "query-")
	}
	q.messages = append(q.messages, m)
	if strings.EqualFold(m.Get("Response"), "Error") {
		q.err = &ResponseError{m.Get("Message")}
	} else if !q.last(m) {
		return true
	}
	delete(c.queries, m.Get("ActionID"))
	close(q.done)
	return true
}

func (c *Conn) close() {
	c.queriesMu.Lock()
	defer c.queriesMu.Unlock()
	c.closed = true
	for id, q := range c.queries {
		q.err = ErrClosed
		delete(c.queries, id)
		close(q.done)
	}
}

// Client keeps one signed-in connection. The callbacks run one at a time, in the order of the messages.
type Client struct {
	Addr, Username, Secret string
	Log                    *slog.Logger

	OnReady   func(*Conn)
	OnMessage func(Message)
	OnLost    func()
}

// Run connects and reconnects until ctx is done.
func (c *Client) Run(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		signedIn, err := c.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if signedIn {
			backoff = time.Second
		}
		wait := backoff
		if errors.Is(err, ErrLoginRefused) {
			wait = refusedBackoff
		}
		c.Log.Warn("AMI connection lost", "error", err, "retry_in", wait.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

func (c *Client) session(ctx context.Context) (signedIn bool, err error) {
	d := net.Dialer{Timeout: dialTimeout}
	nc, err := d.DialContext(ctx, "tcp", c.Addr)
	if err != nil {
		return false, err
	}
	defer nc.Close()
	stop := context.AfterFunc(ctx, func() { nc.Close() })
	defer stop()

	conn := &Conn{c: nc, queries: map[string]*query{}}
	defer conn.close()
	r := bufio.NewReader(nc)
	_ = nc.SetReadDeadline(time.Now().Add(dialTimeout))
	banner, err := r.ReadString('\n')
	if err != nil {
		return false, fmt.Errorf("reading the AMI banner: %w", err)
	}
	if !strings.HasPrefix(banner, "Asterisk Call Manager/") {
		return false, fmt.Errorf("%s is not an Asterisk AMI port", c.Addr)
	}
	if err := conn.Send("Login", "ActionID", "login", "Username", c.Username, "Secret", c.Secret,
		"Events", eventClasses); err != nil {
		return false, err
	}
	for {
		m, err := readMessage(r)
		if err != nil {
			return false, fmt.Errorf("waiting for the AMI login: %w", err)
		}
		if m.Get("ActionID") != "login" {
			continue
		}
		if !strings.EqualFold(m.Get("Response"), "Success") {
			return false, fmt.Errorf("%w: %s", ErrLoginRefused, m.Get("Message"))
		}
		break
	}
	c.Log.Info("connected to Asterisk", "addr", c.Addr, "ami", strings.TrimSpace(strings.TrimPrefix(banner, "Asterisk Call Manager/")))
	if c.OnReady != nil {
		c.OnReady(conn)
	}
	if c.OnLost != nil {
		defer c.OnLost()
	}

	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(pingEvery)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if conn.Send("Ping") != nil {
					nc.Close()
					return
				}
			}
		}
	}()

	for {
		// Pings are answered every 30 seconds, so silence means a dead connection.
		_ = nc.SetReadDeadline(time.Now().Add(silenceTimeout))
		m, err := readMessage(r)
		if err != nil {
			return true, err
		}
		if !conn.answer(m) && c.OnMessage != nil {
			c.OnMessage(m)
		}
	}
}

func readMessage(r *bufio.Reader) (Message, error) {
	m := Message{}
	size := 0
	for {
		line, err := readLine(r, maxMessageBytes-size)
		if err != nil {
			return nil, err
		}
		size += len(line)
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if len(m) == 0 {
				continue
			}
			return m, nil
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		if _, seen := m[key]; !seen {
			m[key] = strings.TrimSpace(value)
		}
	}
}

func readLine(r *bufio.Reader, limit int) (string, error) {
	var b []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(b)+len(part) > limit {
			return "", errors.New("AMI message is too long")
		}
		b = append(b, part...)
		if err == nil {
			return string(b), nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return "", err
		}
	}
}
