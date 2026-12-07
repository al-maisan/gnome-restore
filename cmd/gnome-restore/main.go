// SPDX-License-Identifier: GPL-2.0-or-later

// gnome-restore saves where windows are on GNOME and puts them back after
// the next login. It needs the gnome-restore@al-maisan.github.io extension.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/al-maisan/gnome-restore/internal/daemon"
	"github.com/al-maisan/gnome-restore/internal/exclude"
	"github.com/al-maisan/gnome-restore/internal/shell"
	"github.com/al-maisan/gnome-restore/internal/state"
)

// set by make build
var (
	version   = "dev"
	commit    = ""
	buildTime = ""
)

// versionString is e.g. "gnome-restore v1.0.0 (a1b2c3d, built 2026-12-07T10:00:00Z, go1.26.11)".
func versionString() string {
	var parts []string
	if commit != "" {
		parts = append(parts, commit)
	}
	if buildTime != "" {
		parts = append(parts, "built "+buildTime)
	}
	parts = append(parts, runtime.Version())
	return fmt.Sprintf("gnome-restore %s (%s)", version, strings.Join(parts, ", "))
}

type options struct {
	debug, version bool
	state          string
}

// flags defines the command line; gnome-restore.1 documents every flag.
func flags(o *options) *flag.FlagSet {
	fs := flag.NewFlagSet("gnome-restore", flag.ExitOnError)
	fs.Usage = func() {
		printUsage(fs.Output())
		fs.PrintDefaults()
	}
	fs.BoolVar(&o.debug, "debug", false, "verbose logging")
	fs.StringVar(&o.state, "state", "", "state file (default $XDG_STATE_HOME/gnome-restore/state.json)")
	fs.BoolVar(&o.version, "version", false, "print version and exit")
	return fs
}

func main() {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		e, err := realEnv(os.Stdout, os.Stderr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "gnome-restore: %v\n", err)
			os.Exit(1)
		}
		os.Exit(command(os.Args[1], os.Args[2:], e))
	}
	var o options
	fs := flags(&o)
	_ = fs.Parse(os.Args[1:]) // ExitOnError
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "gnome-restore: unexpected argument %q\n", fs.Arg(0))
		fs.Usage()
		os.Exit(2)
	}
	if o.version {
		fmt.Println(versionString())
		return
	}
	level := slog.LevelInfo
	if o.debug {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)
	if err := run(log, o.state); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, path string) error {
	if path == "" {
		var err error
		if path, err = state.DefaultPath(); err != nil {
			return err
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	client, err := shell.Connect()
	if err != nil {
		return err
	}
	defer client.Close()
	client.OnReplaced = func(pinned, owner string) {
		log.Warn("org.gnome.Shell has a new owner, keeping gnome-shell's connection", "shell", pinned, "owner", owner)
	}

	session, err := sessionID(ctx, client)
	if err != nil {
		return err
	}
	// Works even if gnome-session joins the bus later.
	ending, err := client.SessionOver(ctx)
	if err != nil {
		return err
	}
	excludePath, err := exclude.DefaultPath()
	if err != nil {
		return err
	}
	excluded := &exclude.Watcher{Path: excludePath, OnError: func(err error) {
		log.Warn("cannot read the exclude list, keeping the last one", "err", err)
	}}
	log.Info("started", "version", versionString(), "state", path, "exclude", excludePath)
	d := daemon.New(client, state.Store{Path: path}, session, log)
	d.Ending = ending
	d.Excluded = excluded.Excluded
	return d.Run(ctx)
}

// sessionID is boot id + gnome-shell PID: unique per login.
func sessionID(ctx context.Context, c *shell.Client) (string, error) {
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", err
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	pid, err := c.ShellPID(cctx)
	if err != nil {
		return "", fmt.Errorf("gnome-shell not on the session bus: %w", err)
	}
	return fmt.Sprintf("%s/%d", strings.TrimSpace(string(boot)), pid), nil
}
