package recordings

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const name = "2026/12/25/out-+49 30#1 [100]-1.1.wav"

func read(t *testing.T, s *Source, path string) string {
	t.Helper()
	f, err := s.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// refusal opens a file that cannot be read and tells whether it may still come; ok is false when the error is about
// the source and not about the file.
func refusal(t *testing.T, s *Source, path string) (isMissing, ok bool) {
	t.Helper()
	f, err := s.Open(context.Background(), path)
	if err == nil {
		f.Close()
		t.Fatalf("%s is opened", path)
	}
	var e *Error
	if !errors.As(err, &e) {
		return false, false
	}
	return e.Missing, true
}

func writeRecording(t *testing.T) (dir string) {
	t.Helper()
	dir = t.TempDir()
	file := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("sound"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestFilesOfThisServer(t *testing.T) {
	dir := writeRecording(t)
	same := &Source{}
	if got := read(t, same, filepath.Join(dir, name)); got != "sound" {
		t.Errorf("got %q", got)
	}
	if isMissing, ok := refusal(t, same, dir+"/other.wav"); !isMissing || !ok {
		t.Error("an absent file must be missing")
	}

	mounted := &Source{Address: dir, PBXDir: "/var/spool/asterisk/monitor/"}
	if got := read(t, mounted, "/var/spool/asterisk/monitor/"+name); got != "sound" {
		t.Errorf("got %q", got)
	}
	for _, outside := range []string{"/var/spool/asterisk/voicemail/1.wav", "/var/spool/asterisk/monitor/../1.wav"} {
		if isMissing, ok := refusal(t, mounted, outside); isMissing || !ok {
			t.Errorf("%s must be refused at once", outside)
		}
	}
}

func TestHTTP(t *testing.T) {
	files := http.StripPrefix("/monitor", http.FileServer(http.Dir(writeRecording(t))))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, password, _ := r.BasicAuth(); user != "u" || password != "p" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.HasSuffix(r.URL.Path, "login.wav") {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			return
		}
		files.ServeHTTP(w, r)
	}))
	defer server.Close()
	data := t.TempDir()
	s := &Source{Address: server.URL + "/monitor/", PBXDir: "/rec", Username: "u", Password: "p", DataDir: data}
	if got := read(t, s, "/rec/"+name); got != "sound" {
		t.Errorf("got %q", got)
	}
	if isMissing, ok := refusal(t, s, "/rec/other.wav"); !isMissing || !ok {
		t.Error("404 must mean a missing file")
	}
	if _, ok := refusal(t, s, "/rec/login.wav"); ok {
		t.Error("a web page is a problem of the source")
	}
	s.Password = "wrong"
	if _, ok := refusal(t, s, "/rec/"+name); ok {
		t.Error("a wrong password is a problem of the source")
	}
	if left, _ := os.ReadDir(data); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// The real sftp client and server without the network between them.
func TestSFTP(t *testing.T) {
	client, err := exec.LookPath("sftp")
	if err != nil {
		t.Skip("no sftp client")
	}
	server := ""
	for _, path := range []string{"/usr/lib/openssh/sftp-server", "/usr/libexec/openssh/sftp-server"} {
		if _, err := os.Stat(path); err == nil {
			server = path
		}
	}
	if server == "" {
		t.Skip("no sftp server")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\necho \"$@\" > " + bin + "/args\n[ -e " + bin + "/down ] && exit 255\n" +
		"exec " + client + " -q -b - -D " + server + "\n"
	if err := os.WriteFile(filepath.Join(bin, "sftp"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	dir, data := writeRecording(t), t.TempDir()
	same := &Source{Address: "sftp://root@pbx:2222", Key: "/etc/key", DataDir: data}
	if got := read(t, same, filepath.Join(dir, name)); got != "sound" {
		t.Errorf("got %q", got)
	}
	args, _ := os.ReadFile(filepath.Join(bin, "args"))
	if !strings.Contains(string(args), "-i /etc/key ") || !strings.HasSuffix(string(args), " sftp://root@pbx:2222\n") {
		t.Errorf("arguments %s", args)
	}
	other := &Source{Address: "sftp://root@pbx" + dir, PBXDir: "/rec", Key: "/etc/key", DataDir: data}
	if got := read(t, other, "/rec/"+name); got != "sound" {
		t.Errorf("got %q", got)
	}
	if isMissing, ok := refusal(t, other, "/rec/other.wav"); !isMissing || !ok {
		t.Error("an absent file must be missing")
	}
	if isMissing, ok := refusal(t, other, "/rec/a\"\nrm b.wav"); isMissing || !ok {
		t.Error("a name with another command is accepted")
	}
	if err := os.WriteFile(filepath.Join(bin, "down"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := refusal(t, other, "/rec/"+name); ok {
		t.Error("a lost connection is a problem of the source")
	}
	if left, _ := os.ReadDir(data); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}
