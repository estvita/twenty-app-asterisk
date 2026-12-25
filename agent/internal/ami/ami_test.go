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
	"testing"
	"time"
)

func TestClientSignsInDeliversAndReconnects(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	logins := make(chan string, 2)
	go func() {
		for i := 0; ; i++ {
			c, err := l.Accept()
			if err != nil {
				return
			}
			io.WriteString(c, "Asterisk Call Manager/11.0.0\r\n")
			r, login := bufio.NewReader(c), ""
			for !strings.HasSuffix(login, "\r\n\r\n") {
				line, err := r.ReadString('\n')
				if err != nil {
					return
				}
				login += line
			}
			logins <- login
			io.WriteString(c, "Response: Success\r\nActionID: login\r\nMessage: Authentication accepted\r\n\r\n"+
				"Event: Newchannel\r\nChannel: PJSIP/100-00000001\r\nCallerIDName: A: B\r\nChanVariable: a=1\r\nChanVariable: b=2\r\n\r\n")
			if i == 0 {
				c.Close()
			}
		}
	}()

	ctx, cancel := context.WithCancel(context.Background())
	got, lost, ready := make(chan Message, 2), 0, 0
	client := &Client{Addr: l.Addr().String(), Username: "agent", Secret: "s",
		Log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		OnReady: func(*Conn) { ready++ }, OnLost: func() { lost++ }, OnMessage: func(m Message) { got <- m }}
	stopped := make(chan struct{})
	go func() { client.Run(ctx); close(stopped) }()
	for range 2 {
		select {
		case m := <-got:
			if m.Get("event") != "Newchannel" || m.Get("CallerIDName") != "A: B" || m.Get("ChanVariable") != "a=1" {
				t.Errorf("got %v", m)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no event")
		}
	}
	cancel()
	<-stopped
	if ready != 2 || lost != 2 {
		t.Errorf("ready %d, lost %d", ready, lost)
	}
	if login := <-logins; !strings.Contains(login, "Username: agent\r\nSecret: s\r\nEvents: call,dialplan,user\r\n") {
		t.Errorf("login %q", login)
	}
}

func TestQuery(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	conn := &Conn{c: client, queries: map[string]*query{}}
	go io.Copy(io.Discard, server)
	ask := func(answer ...Message) ([]Message, error) {
		t.Helper()
		id := fmt.Sprintf("query-%d", conn.lastQuery+1)
		go func() {
			for {
				conn.queriesMu.Lock()
				waiting := conn.queries[id] != nil
				conn.queriesMu.Unlock()
				if waiting {
					break
				}
				time.Sleep(time.Millisecond)
			}
			for _, m := range answer {
				m["actionid"] = id
				if !conn.answer(m) {
					t.Errorf("%v is not taken", m)
				}
			}
			if len(answer) == 0 {
				conn.close()
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return conn.Query(ctx, "Any")
	}

	got, err := ask(Message{"response": "Success", "eventlist": "start"}, Message{"event": "Entry"},
		Message{"event": "Done", "eventlist": "Complete"}, Message{"event": "Late"})
	if err != nil || len(got) != 3 {
		t.Errorf("list: %v, %v", got, err)
	}
	if got, err := ask(Message{"response": "Success", "context": "from-internal"}); err != nil || len(got) != 1 {
		t.Errorf("single: %v, %v", got, err)
	}
	var refused *ResponseError
	if _, err := ask(Message{"response": "Error", "message": "Permission denied"}); !errors.As(err, &refused) || !refused.Forbidden() {
		t.Errorf("refusal: %v", err)
	}
	if conn.answer(Message{"event": "Newchannel"}) {
		t.Error("an ordinary event is taken for an answer")
	}
	if _, err := ask(); !errors.Is(err, ErrClosed) {
		t.Errorf("closed while waiting: %v", err)
	}
	if _, err := conn.Query(context.Background(), "Any"); !errors.Is(err, ErrClosed) {
		t.Errorf("closed before: %v", err)
	}
}

func TestOriginate(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	conn := &Conn{c: client, queries: map[string]*query{}}
	originate := func(answer ...Message) (Message, error) {
		t.Helper()
		go func() {
			action, err := readMessage(bufio.NewReader(server))
			if err != nil || action.Get("Action") != "Originate" || action.Get("Async") != "true" ||
				action.Get("Channel") != "PJSIP/100" {
				t.Errorf("sent %v, error %v", action, err)
			}
			for _, m := range answer {
				m["actionid"] = action.Get("ActionID")
				conn.answer(m)
			}
		}()
		return conn.Originate(t.Context(), "Channel", "PJSIP/100")
	}
	got, err := originate(Message{"response": "Success", "message": "Originate successfully queued"},
		Message{"event": "OriginateResponse", "response": "Failure", "reason": "5"})
	if err != nil || got.Get("Reason") != "5" {
		t.Errorf("got %v, %v", got, err)
	}
	var refused *ResponseError
	if _, err := originate(Message{"response": "Error", "message": "Permission denied"}); !errors.As(err, &refused) {
		t.Errorf("refusal: %v", err)
	}
}

func TestSendRefusesLineBreaks(t *testing.T) {
	if err := (&Conn{}).Send("Originate", "Exten", "1\r\nAction: Command"); err == nil {
		t.Error("a line break is accepted")
	}
}

func TestReadMessageLimit(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("Key: " + strings.Repeat("x", maxMessageBytes) + "\r\n\r\n"))
	if _, err := readMessage(r); err == nil {
		t.Error("an endless line is accepted")
	}
}
