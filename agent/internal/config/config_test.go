package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestExample(t *testing.T) {
	data, err := os.ReadFile("../../examples/config.ini")
	if err != nil {
		t.Fatal(err)
	}
	filled := strings.Replace(string(data), "username =\nsecret =\n", "username = agent\nsecret = s#1\n", 1)
	filled = strings.Replace(filled, "url =\nsecret =\n",
		"url = https://crm.example.com/s/\nsecret = 0123456789#;=abcdef0123456789abcdef\n", 1)
	cfg, err := parse(strings.NewReader(filled))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TwentyURL != "https://crm.example.com/s" || cfg.TwentySecret != "0123456789#;=abcdef0123456789abcdef" ||
		cfg.AMIAddr != "127.0.0.1:5038" || cfg.AMISecret != "s#1" || cfg.CheckEvery != 30*time.Second ||
		cfg.Recordings != (Recordings{PBXDir: "/var/spool/asterisk/monitor"}) {
		t.Errorf("got %+v", cfg)
	}
	if _, err := parse(strings.NewReader(string(data))); err == nil {
		t.Error("an example without secrets is accepted")
	}
}

func TestRecordings(t *testing.T) {
	const ok = "[asterisk]\nusername = a\nsecret = b\n" +
		"[twenty]\nurl = https://crm.example.com/s\nsecret = 0123456789abcdef0123456789abcdef\n[recordings]\n"
	for text, want := range map[string]bool{
		"":                                      true,
		"source = /mnt/pbx":                     true,
		"source = https://pbx/monitor":          true,
		"source = sftp://root@pbx\nkey = /k":    true,
		"source = monitor":                      false,
		"source = ftp://pbx/monitor":            false,
		"source = sftp://root@pbx":              false,
		"source = sftp://pbx\nkey = /k":         false,
		"source = sftp://root:p@pbx\nkey = /k":  false,
		"source = http://u:p@pbx/monitor":       false,
		"source = /mnt/pbx\npbx_dir = monitor":  false,
		"source = /mnt/pbx\npbx_dir = /monitor": true,
	} {
		if _, err := parse(strings.NewReader(ok + text)); (err == nil) != want {
			t.Errorf("%q: error %v", text, err)
		}
	}
}

func TestHTTP(t *testing.T) {
	const ok = "[asterisk]\nusername = a\nsecret = b\n" +
		"[twenty]\nurl = https://crm.example.com/s\nsecret = 0123456789abcdef0123456789abcdef\n[http]\n"
	for text, want := range map[string]bool{
		"":                                    true,
		"listen = :8443":                      true,
		"listen = 10.0.0.1:8443":              true,
		"listen = :8443\ncert = /c\nkey = /k": true,
		"listen = 8443":                       false,
		"listen = 10.0.0.1:":                  false,
		"listen = :8443\ncert = /c":           false,
	} {
		if _, err := parse(strings.NewReader(ok + text)); (err == nil) != want {
			t.Errorf("%q: error %v", text, err)
		}
	}
}

func TestMistakes(t *testing.T) {
	const ok = "[asterisk]\nusername = a\nsecret = b\n" +
		"[twenty]\nurl = https://crm.example.com/s\nsecret = 0123456789abcdef0123456789abcdef\n"
	if _, err := parse(strings.NewReader(ok)); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"typo in a key":         "[asterisk]\nuser = a\n" + ok,
		"no AMI user":           strings.Replace(ok, "username = a\n", "", 1),
		"no address":            strings.Replace(ok, "url = https://crm.example.com/s\n", "", 1),
		"short secret":          strings.Replace(ok, "0123456789abcdef0", "", 1),
		"line without a value":  ok + "check_every\n",
		"checks too often":      ok + "check_every = 1\n",
		"check is not a number": ok + "check_every = 30s\n",
	} {
		if _, err := parse(strings.NewReader(text)); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}
