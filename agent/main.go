// Command twenty-agent reports the calls of an Asterisk PBX to Twenty CRM and places the calls started there.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/estvita/twenty-app-asterisk/agent/internal/ami"
	"github.com/estvita/twenty-app-asterisk/agent/internal/calls"
	"github.com/estvita/twenty-app-asterisk/agent/internal/config"
	"github.com/estvita/twenty-app-asterisk/agent/internal/contexts"
	"github.com/estvita/twenty-app-asterisk/agent/internal/dialer"
	"github.com/estvita/twenty-app-asterisk/agent/internal/files"
	"github.com/estvita/twenty-app-asterisk/agent/internal/outbox"
	"github.com/estvita/twenty-app-asterisk/agent/internal/receiver"
	"github.com/estvita/twenty-app-asterisk/agent/internal/recordings"
	"github.com/estvita/twenty-app-asterisk/agent/internal/twenty"
)

// version is set by the release build.
var version = "dev"

const (
	callTTL = 12 * time.Hour
	syncID  = "sync-channels"

	// A recording that is not there a day after the call is given up. Some PBXs copy their files once a night.
	recordingTTL = 24 * time.Hour
	// A WAV file without sound has only its header.
	emptyRecording = 44
)

// Asterisk finishes the file shortly after the call.
var recordingDelay = 10 * time.Second

func main() {
	path := flag.String("config", "/etc/twenty-agent/config.ini", "configuration file")
	dryRun := flag.Bool("dry-run", false, "print finished calls instead of sending them to Twenty")
	verbose := flag.Bool("verbose", false, "also log the calls that are not reported and why")
	showVersion := flag.Bool("version", false, "print the version")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	if err := run(*path, *dryRun, log); err != nil {
		log.Error("cannot start", "error", err)
		os.Exit(1)
	}
}

func run(path string, dryRun bool, log *slog.Logger) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0o007 != 0 {
		log.Warn("the configuration holds secrets but every user of this server can read it", "file", path)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if strings.HasPrefix(cfg.TwentyURL, "http://") {
		log.Warn("calls go to Twenty without encryption: use https", "url", cfg.TwentyURL)
	}
	app := twenty.NewClient(cfg.TwentyURL, cfg.TwentySecret, "twenty-agent/"+version)
	a := &agent{log: log, contexts: &contexts.Syncer{Client: app, Every: cfg.CheckEvery, Log: log},
		dialer: &dialer.Dialer{Log: log}}
	if cfg.HTTP.Listen != "" {
		listener, err := receiver.Listen(cfg.HTTP.Listen, cfg.HTTP.Cert, cfg.HTTP.Key)
		if err != nil {
			return fmt.Errorf("[http]: %w", err)
		}
		log.Info("waiting for calls from Twenty", "addr", listener.Addr().String(), "encrypted", cfg.HTTP.Cert != "")
		go (&receiver.Receiver{Secret: cfg.TwentySecret, Dialer: a.dialer, Log: log}).Serve(ctx, listener)
	}
	var sending sync.WaitGroup
	if dryRun {
		a.finished = printCall
	} else {
		r := &recorder{log: log, app: app, source: &recordings.Source{
			Address: cfg.Recordings.Source, PBXDir: cfg.Recordings.PBXDir, Username: cfg.Recordings.Username,
			Password: cfg.Recordings.Password, Key: cfg.Recordings.Key, DataDir: cfg.DataDir,
		}}
		recorded, err := outbox.Open(filepath.Join(cfg.DataDir, "recordings"), "recording", r.send, log)
		if err != nil {
			return err
		}
		// Recordings have their own queue: a long upload does not hold up the calls.
		box, err := outbox.Open(filepath.Join(cfg.DataDir, "calls"), "call", func(ctx context.Context, call calls.Call) error {
			if err := app.SendCall(ctx, call); err != nil || call.Recording == "" {
				return err
			}
			return recorded.Put(call)
		}, log)
		if err != nil {
			return err
		}
		a.stateFile = filepath.Join(cfg.DataDir, "active.json")
		a.contexts.File = filepath.Join(cfg.DataDir, "contexts.json")
		a.finished = func(call calls.Call) {
			if err := box.Put(call); err != nil {
				log.Error("a call is lost: it cannot be saved", "call", call.ID, "error", err)
			}
		}
		sending.Go(func() { box.Run(ctx) })
		sending.Go(func() { recorded.Run(ctx) })
	}
	a.tracker = calls.NewTracker(calls.Options{Log: log, Finished: a.finished, Seen: a.contexts.Seen})
	a.contexts.Apply = a.tracker.SetContexts
	a.contexts.Start()
	go a.contexts.Run(ctx)
	a.restore()
	go a.expire(ctx)

	client := &ami.Client{Addr: cfg.AMIAddr, Username: cfg.AMIUsername, Secret: cfg.AMISecret, Log: log,
		OnReady: a.ready, OnMessage: a.message, OnLost: a.lost}
	client.Run(ctx)
	a.save()
	sending.Wait()
	return nil
}

func printCall(call calls.Call) {
	data, _ := json.MarshalIndent(call, "", "  ")
	fmt.Println(string(data))
}

type recorder struct {
	log    *slog.Logger
	source *recordings.Source
	app    *twenty.Client
}

// send attaches the recording of a call that Twenty already has.
func (r *recorder) send(ctx context.Context, call calls.Call) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Until(call.EndedAt.Add(recordingDelay))):
	}
	file, err := r.source.Open(ctx, call.Recording)
	if err != nil {
		var problem *recordings.Error
		if errors.As(err, &problem) && time.Since(call.EndedAt) > recordingTTL {
			problem.Missing = false
		}
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Size() <= emptyRecording {
		r.log.Info("the recording is empty", "call", call.ID, "file", call.Recording)
		return nil
	}
	return r.app.SendRecording(ctx, call.ID, path.Base(call.Recording), file, info.Size())
}

type agent struct {
	log       *slog.Logger
	contexts  *contexts.Syncer
	dialer    *dialer.Dialer
	tracker   *calls.Tracker
	finished  func(calls.Call)
	stateFile string

	// After a reconnect the channels known before it are compared with the channels of the PBX: a missing one was
	// hung up in between.
	lostAt  time.Time
	pending map[string]bool
}

func (a *agent) ready(conn *ami.Conn) {
	a.contexts.Connected(conn)
	a.dialer.Connected(conn)
	a.pending = nil
	known := a.tracker.Channels()
	if len(known) == 0 {
		return
	}
	a.pending = make(map[string]bool, len(known))
	for _, id := range known {
		a.pending[id] = true
	}
	if err := conn.Send("CoreShowChannels", "ActionID", syncID); err != nil {
		a.log.Warn("cannot ask for the current channels", "error", err)
	}
}

func (a *agent) message(m ami.Message) {
	if a.pending != nil && m.Get("ActionID") == syncID {
		a.sync(m)
		return
	}
	a.tracker.Handle(m)
}

func (a *agent) sync(m ami.Message) {
	switch {
	case strings.EqualFold(m.Get("Response"), "Error"):
		a.log.Warn("Asterisk does not list its channels; give the AMI user the \"system\" or \"reporting\" write class",
			"error", m.Get("Message"))
		a.pending = nil
	case m.Get("Event") == "CoreShowChannel":
		delete(a.pending, m.Get("Uniqueid"))
	case m.Get("Event") == "CoreShowChannelsComplete":
		for id := range a.pending {
			a.tracker.Gone(id, a.lostAt)
		}
		a.pending = nil
	}
}

func (a *agent) lost() {
	a.contexts.Lost()
	a.dialer.Connected(nil)
	a.lostAt = time.Now()
}

func (a *agent) expire(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			a.tracker.Expire(now.Add(-callTTL))
		}
	}
}

type savedState struct {
	SavedAt time.Time      `json:"saved_at"`
	Calls   []*calls.State `json:"calls"`
}

func (a *agent) save() {
	states := a.tracker.Save()
	if a.stateFile == "" || len(states) == 0 {
		return
	}
	if err := files.WriteJSON(a.stateFile, savedState{time.Now(), states}); err != nil {
		a.log.Error("current calls are not saved", "error", err)
		return
	}
	a.log.Info("current calls saved", "calls", len(states))
}

func (a *agent) restore() {
	if a.stateFile == "" {
		return
	}
	var saved savedState
	err := files.ReadJSON(a.stateFile, &saved)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		a.log.Error("saved calls cannot be read", "error", err)
	} else {
		a.tracker.Restore(saved.Calls)
		a.tracker.Expire(time.Now().Add(-callTTL))
		a.lostAt = saved.SavedAt
	}
	if err := os.Remove(a.stateFile); err != nil {
		a.log.Error("saved calls cannot be removed", "error", err)
	}
}
