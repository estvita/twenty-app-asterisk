// Package config reads the agent's config.ini.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	TwentyURL    string
	TwentySecret string
	// CheckEvery is how often the agent asks Twenty for changes of the settings.
	CheckEvery time.Duration

	AMIAddr     string
	AMIUsername string
	AMISecret   string

	Recordings Recordings

	HTTP HTTP

	DataDir string
}

// HTTP is where the agent takes the requests of Twenty for click-to-call.
type HTTP struct {
	// Listen is empty when click-to-call is off.
	Listen    string
	Cert, Key string
}

// Recordings tells where the agent finds the recorded calls.
type Recordings struct {
	// Source is empty when Asterisk runs on this server, otherwise a directory or an http, https or sftp URL.
	Source string
	// PBXDir is the directory of the PBX that Source leads to.
	PBXDir             string
	Username, Password string
	Key                string
}

const (
	defaultPBXDir = "/var/spool/asterisk/monitor"

	defaultDataDir  = "/var/lib/twenty-agent"
	minSecretLength = 32

	defaultCheck = 30
	minCheck     = 10
	maxCheck     = 3600
)

// Load reads and checks the file.
func Load(path string) (*Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg, err := parse(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

var knownKeys = map[string]bool{
	"twenty.url": true, "twenty.secret": true, "twenty.check_every": true,
	"asterisk.host": true, "asterisk.port": true, "asterisk.username": true, "asterisk.secret": true,
	"recordings.source": true, "recordings.pbx_dir": true, "recordings.username": true, "recordings.password": true,
	"recordings.key": true,
	"http.listen":    true, "http.cert": true, "http.key": true,
	"agent.data_dir": true,
}

func parse(r io.Reader) (*Config, error) {
	values := map[string]string{}
	section := ""
	scanner := bufio.NewScanner(r)
	for n := 1; scanner.Scan(); n++ {
		line := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\ufeff"))
		// Only whole-line comments: a secret may contain # or ;
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' && line[len(line)-1] == ']' {
			section = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line %d: expected key = value", n)
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		name := section + "." + key
		if !knownKeys[name] {
			return nil, fmt.Errorf("line %d: unknown setting %q in section [%s]", n, key, section)
		}
		values[name] = value
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}

	or := func(name, fallback string) string {
		if v := values[name]; v != "" {
			return v
		}
		return fallback
	}
	cfg := &Config{
		TwentyURL:    strings.TrimRight(values["twenty.url"], "/"),
		TwentySecret: values["twenty.secret"],
		AMIAddr:      net.JoinHostPort(or("asterisk.host", "127.0.0.1"), or("asterisk.port", "5038")),
		AMIUsername:  values["asterisk.username"],
		AMISecret:    values["asterisk.secret"],
		Recordings: Recordings{
			Source: values["recordings.source"], PBXDir: or("recordings.pbx_dir", defaultPBXDir),
			Username: values["recordings.username"], Password: values["recordings.password"], Key: values["recordings.key"],
		},
		HTTP:    HTTP{values["http.listen"], values["http.cert"], values["http.key"]},
		DataDir: or("agent.data_dir", or2(os.Getenv("STATE_DIRECTORY"), defaultDataDir)),
	}
	seconds, err := strconv.Atoi(or("twenty.check_every", strconv.Itoa(defaultCheck)))
	if err != nil || seconds < minCheck || seconds > maxCheck {
		return nil, fmt.Errorf("[twenty] check_every must be %d to %d seconds", minCheck, maxCheck)
	}
	cfg.CheckEvery = time.Duration(seconds) * time.Second
	return cfg, cfg.check()
}

func or2(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

func (c *Config) check() error {
	if c.AMIUsername == "" || c.AMISecret == "" {
		return errors.New("[asterisk] username and secret are required")
	}
	u, err := url.Parse(c.TwentyURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("[twenty] url must be the App URL of the Asterisk app, such as https://crm.example.com/s")
	}
	if len(c.TwentySecret) < minSecretLength {
		return fmt.Errorf("[twenty] secret must have at least %d characters", minSecretLength)
	}
	if err := c.HTTP.check(); err != nil {
		return err
	}
	return c.Recordings.check()
}

func (h HTTP) check() error {
	if _, port, err := net.SplitHostPort(h.Listen); h.Listen != "" && (err != nil || port == "") {
		return errors.New("[http] listen must be a port, such as :8443, or an address with a port")
	}
	if (h.Cert == "") != (h.Key == "") {
		return errors.New("[http] cert and key go together")
	}
	return nil
}

func (r Recordings) check() error {
	if r.PBXDir[0] != '/' {
		return errors.New("[recordings] pbx_dir must begin with /")
	}
	if r.Source == "" || r.Source[0] == '/' {
		return nil
	}
	u, err := url.Parse(r.Source)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "sftp") {
		return errors.New("[recordings] source must be a directory or an address that begins with http://, https:// or sftp://")
	}
	if u.Scheme == "sftp" && (u.User.Username() == "" || r.Key == "") {
		return errors.New("[recordings] sftp needs a user, as in sftp://user@pbx, and a private key in key")
	}
	if _, inURL := u.User.Password(); inURL || (u.Scheme != "sftp" && u.User != nil) {
		return errors.New("[recordings] source must not hold a password; use username and password")
	}
	return nil
}
