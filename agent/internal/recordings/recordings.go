// Package recordings reads the recorded calls, which Asterisk keeps as files.
package recordings

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const downloadTimeout = 15 * time.Minute

// Source is the place of the files.
type Source struct {
	// Address is empty when Asterisk runs on this server. Otherwise it is a directory of this server or an http,
	// https or sftp URL.
	Address string
	// PBXDir is the directory of the PBX that Address leads to.
	PBXDir string
	// Username and Password are for http and https; sftp has its user in the URL and takes the private key Key.
	Username, Password, Key string
	// DataDir takes the file while it is downloaded and the keys of known SSH servers.
	DataDir string
}

// Error concerns one file only: the next one is worth trying.
type Error struct {
	Reason string
	// Missing means that the file is not there, though it may still come.
	Missing bool
}

func (e *Error) Error() string { return e.Reason }

// Rejected means that this file will never be read.
func (e *Error) Rejected() bool { return !e.Missing }

func (e *Error) OneCall() bool { return true }

func missing(name string) error { return &Error{Reason: "no recording " + name, Missing: true} }

// Open returns a recording by its path on the PBX. The caller closes the file; a downloaded one disappears then.
func (s *Source) Open(ctx context.Context, name string) (*os.File, error) {
	name = path.Clean(name)
	if s.Address == "" {
		return openLocal(name)
	}
	u, err := url.Parse(s.Address)
	if err != nil {
		return nil, err
	}
	// An sftp server without a directory has the same paths as Asterisk.
	if u.Scheme != "sftp" || strings.Trim(u.Path, "/") != "" {
		below, ok := strings.CutPrefix(name, strings.TrimRight(s.PBXDir, "/")+"/")
		if !ok {
			return nil, &Error{Reason: fmt.Sprintf("the recording %s is outside [recordings] pbx_dir", name)}
		}
		name = path.Join("/", u.Path, below)
	}
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	switch u.Scheme {
	case "sftp":
		return s.sftp(ctx, u, name)
	case "http", "https":
		u.Path, u.RawPath = name, ""
		return s.http(ctx, u.String())
	}
	return openLocal(name)
}

func openLocal(name string) (*os.File, error) {
	f, err := os.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, missing(name)
	}
	return f, err
}

func (s *Source) http(ctx context.Context, address string) (*os.File, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	if s.Username != "" {
		req.SetBasicAuth(s.Username, s.Password)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, missing(address)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%s: %s", address, resp.Status)
	case strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html"):
		return nil, fmt.Errorf("%s: a web page, not a recording", address)
	}
	f, err := os.CreateTemp(s.DataDir, ".recording-*")
	if err != nil {
		return nil, err
	}
	// The open file stays readable and leaves nothing behind.
	if err = os.Remove(f.Name()); err == nil {
		if _, err = io.Copy(f, resp.Body); err == nil {
			_, err = f.Seek(0, io.SeekStart)
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// sftp uses the OpenSSH client: it also works with old servers of hardware PBXs, as the server's ssh_config says.
func (s *Source) sftp(ctx context.Context, u *url.URL, name string) (*os.File, error) {
	if strings.ContainsAny(name, "\"\\\r\n") {
		return nil, &Error{Reason: fmt.Sprintf("the name of the recording %q is not supported over sftp", name)}
	}
	dir, err := os.MkdirTemp(s.DataDir, ".recording-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "file")
	server := url.URL{Scheme: u.Scheme, User: u.User, Host: u.Host}
	cmd := exec.CommandContext(ctx, "sftp", "-q", "-b", "-", "-i", s.Key,
		"-o", "IdentitiesOnly=yes", "-o", "ConnectTimeout=15", "-o", "StrictHostKeyChecking=accept-new",
		"-o", "UserKnownHostsFile="+filepath.Join(s.DataDir, "known_hosts"), server.String())
	cmd.Stdin = strings.NewReader(fmt.Sprintf("get \"%s\" \"%s\"\n", name, file))
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		reason := strings.Join(strings.Fields(stderr.String()), " ")
		if strings.Contains(reason, "not found") || strings.Contains(reason, "No such file") {
			return nil, missing(server.String() + name)
		}
		return nil, fmt.Errorf("sftp: %w: %s", err, reason)
	}
	return os.Open(file)
}
