package main

import (
	"bufio"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/estvita/twenty-app-asterisk/agent/internal/calls"
	"github.com/estvita/twenty-app-asterisk/agent/internal/twenty"
)

// The whole agent against a fake PBX and a fake Twenty: the contexts are kept from the previous start, the connection
// drops during a call, the hangup is missed, and Twenty refuses the first delivery. Then a member calls from Twenty.
func TestAgent(t *testing.T) {
	pbx, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pbx.Close()
	go func() {
		for i := 0; ; i++ {
			c, err := pbx.Accept()
			if err != nil {
				return
			}
			go servePBX(c, i)
		}
	}()

	const contexts = `{"contexts":{"from-pstn":"external","from-internal":"internal"}}`
	received := make(chan calls.Call, 1)
	uploaded := make(chan string, 1)
	attempts := 0
	var crm *httptest.Server
	crm = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/asterisk/contexts":
			io.WriteString(w, contexts)
			return
		case "/asterisk/recordings":
			body, _ := io.ReadAll(r.Body)
			target := `{"file_id":"f","url":"` + crm.URL + `/file","content_type":"audio/x"}`
			if strings.Contains(string(body), "file_id") {
				target = "null"
			}
			io.WriteString(w, `{"id":"1.1","upload":`+target+`}`)
			return
		case "/file":
			body, _ := io.ReadAll(r.Body)
			uploaded <- string(body)
			return
		}
		var call calls.Call
		if err := json.NewDecoder(r.Body).Decode(&call); err != nil {
			t.Error(err)
		}
		if attempts++; attempts == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"id": call.ID})
		received <- call
	}))
	defer crm.Close()

	dir := t.TempDir()
	sound := strings.Repeat("sound ", 10)
	if err := os.WriteFile(filepath.Join(dir, "1.1.wav"), []byte(sound), 0o600); err != nil {
		t.Fatal(err)
	}
	recordingDelay = 0
	host, port, _ := net.SplitHostPort(pbx.Addr().String())
	listen := freeAddress(t)
	secret := strings.Repeat("s", 32)
	path := filepath.Join(dir, "config.ini")
	if err := os.WriteFile(path, []byte("[twenty]\nurl = "+crm.URL+"\nsecret = "+secret+
		"\n[asterisk]\nhost = "+host+"\nport = "+port+"\nusername = u\nsecret = p\n[agent]\ndata_dir = "+dir+
		"\n[recordings]\nsource = "+dir+"\npbx_dir = /rec\n[http]\nlisten = "+listen+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "contexts.json"), []byte(`{"from-pstn":"external","from-internal":"internal"}`),
		0o600); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- run(path, false, slog.New(slog.NewTextHandler(io.Discard, nil))) }()

	select {
	case call := <-received:
		if call.ID != "1.1" || call.Status != calls.Answered || call.Extension != "100" {
			t.Errorf("got %+v", call)
		}
	case err := <-stopped:
		t.Fatalf("the agent stopped: %v", err)
	case <-time.After(20 * time.Second):
		t.Fatal("the call did not arrive")
	}
	select {
	case got := <-uploaded:
		if got != sound {
			t.Errorf("uploaded %q", got)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the recording did not arrive")
	}
	if got := dial(t, "http://"+listen, secret); got != `{"ok":false,"problem":"UNAVAILABLE"}` {
		t.Errorf("a call from Twenty: %s", got)
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	// The call that is still going on is kept for the next start.
	saved, err := os.ReadFile(filepath.Join(dir, "active.json"))
	if err != nil || !strings.Contains(string(saved), `"id":"2.1"`) || strings.Contains(string(saved), `"id":"1.1"`) {
		t.Errorf("saved %s, error %v", saved, err)
	}
}

func freeAddress(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func dial(t *testing.T, agent, secret string) string {
	const body = `{"extension":"100","number":"87010000001"}`
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	r, err := http.NewRequest(http.MethodPost, agent+"/dial", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("X-Asterisk-Timestamp", timestamp)
	r.Header.Set("X-Asterisk-Signature", twenty.Sign(secret, timestamp, "/dial", []byte(body)))
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(resp.Body)
	return strings.TrimSpace(string(answer))
}

func servePBX(c net.Conn, session int) {
	defer c.Close()
	send := func(lines string) {
		io.WriteString(c, strings.ReplaceAll(strings.TrimSpace(lines), "\n", "\r\n")+"\r\n\r\n")
	}
	io.WriteString(c, "Asterisk Call Manager/11.0.0\r\n")
	r := bufio.NewReader(c)
	action := func() string {
		text := ""
		for !strings.HasSuffix(text, "\r\n\r\n") {
			line, err := r.ReadString('\n')
			if err != nil {
				return ""
			}
			text += line
		}
		return text
	}
	action()
	send("Response: Success\nActionID: login")
	if session == 0 {
		send("Event: Newchannel\nUniqueid: 1.1\nLinkedid: 1.1\nChannel: PJSIP/trunk-00000001\nContext: from-pstn\nCallerIDNum: 87010000001\nExten: 77270000000")
		send("Event: Newchannel\nUniqueid: 1.2\nLinkedid: 1.1\nChannel: PJSIP/100-00000002\nContext: from-internal")
		send("Event: DialEnd\nUniqueid: 1.1\nLinkedid: 1.1\nDestUniqueid: 1.2\nDestChannel: PJSIP/100-00000002\nDialStatus: ANSWER")
		send("Event: VarSet\nUniqueid: 1.1\nLinkedid: 1.1\nVariable: MIXMONITOR_FILENAME\nValue: /rec/1.1.wav")
		send("Event: Newchannel\nUniqueid: 2.1\nLinkedid: 2.1\nChannel: PJSIP/trunk-00000003\nContext: from-pstn\nCallerIDNum: 87010000002\nExten: 77270000000")
		return
	}
	for text := action(); text != ""; text = action() {
		_, id, _ := strings.Cut(text, "ActionID: ")
		id, _, _ = strings.Cut(id, "\r\n")
		action, _, _ := strings.Cut(strings.TrimPrefix(text, "Action: "), "\r\n")
		switch action {
		case "CoreShowChannels":
			send("Response: Success\nActionID: " + id)
			send("Event: CoreShowChannel\nActionID: " + id + "\nUniqueid: 2.1")
			send("Event: CoreShowChannelsComplete\nActionID: " + id)
		case "SIPshowpeer":
			send("Response: Success\nActionID: " + id + "\nContext: from-internal")
		case "Originate":
			send("Response: Success\nActionID: " + id)
			send("Event: OriginateResponse\nActionID: " + id + "\nResponse: Failure")
		default:
			send("Response: Error\nActionID: " + id + "\nMessage: Invalid/unknown command")
		}
	}
}
