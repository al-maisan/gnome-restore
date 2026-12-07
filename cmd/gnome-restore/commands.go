// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/al-maisan/gnome-restore/internal/exclude"
	"github.com/al-maisan/gnome-restore/internal/shell"
	"github.com/al-maisan/gnome-restore/internal/window"
)

// commands are the subcommands; gnome-restore.1 documents each of them.
var commands = map[string]string{
	"windows": "list the apps with open windows and whether they are excluded",
	"exclude": "exclude apps: never save or restore their windows (no app: print the list)",
	"include": "take apps off the exclude list",
	"help":    "print this help",
}

// env is what the commands need from the outside, so tests can fake it.
type env struct {
	stdout, stderr io.Writer
	excludePath    string
	list           func(context.Context) (window.Snapshot, error)
}

// command runs a subcommand and returns the exit code.
func command(name string, args []string, e env) int {
	fail := func(err error) int {
		fmt.Fprintf(e.stderr, "gnome-restore %s: %v\n", name, err)
		return 1
	}
	switch name {
	case "help":
		printUsage(e.stdout)
		return 0
	case "windows":
		if len(args) > 0 {
			return usageError(e.stderr, "windows takes no arguments")
		}
		return windows(e, fail)
	case "exclude":
		if len(args) == 0 {
			classes, err := exclude.Load(e.excludePath)
			if err != nil {
				return fail(err)
			}
			for _, c := range classes {
				fmt.Fprintln(e.stdout, show(c))
			}
			return 0
		}
		added, err := exclude.Add(e.excludePath, args)
		if err != nil {
			return fail(err)
		}
		report(e.stdout, args, added, "excluded", "already excluded")
		return 0
	case "include":
		if len(args) == 0 {
			return usageError(e.stderr, "include needs at least one app")
		}
		removed, err := exclude.Remove(e.excludePath, args)
		if err != nil {
			return fail(err)
		}
		report(e.stdout, args, removed, "included", "not excluded")
		return 0
	}
	return usageError(e.stderr, fmt.Sprintf("unknown command %q", name))
}

func windows(e env, fail func(error) int) int {
	excluded, err := exclude.Load(e.excludePath)
	if err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	snap, err := e.list(ctx)
	if err != nil {
		return fail(fmt.Errorf("cannot list windows (%w); is the extension on? After installing, log out and back in once, then run: gnome-extensions enable gnome-restore@al-maisan.github.io", err))
	}
	count := map[string]int{}
	for _, w := range snap.Windows {
		count[w.Class]++
	}
	isExcluded := map[string]bool{}
	for _, c := range excluded {
		isExcluded[c] = true
		if _, ok := count[c]; !ok {
			count[c] = 0 // listed but not open now
		}
	}
	classes := make([]string, 0, len(count))
	for c := range count {
		classes = append(classes, c)
	}
	sort.Strings(classes)
	tw := tabwriter.NewWriter(e.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "APP\tWINDOWS\t")
	for _, c := range classes {
		mark := ""
		if isExcluded[c] {
			mark = "excluded"
		}
		fmt.Fprintf(tw, "%s\t%d\t%s\n", show(c), count[c], mark)
	}
	if err := tw.Flush(); err != nil {
		return fail(err)
	}
	return 0
}

// report prints, per app asked for, whether it changed.
func report(w io.Writer, asked, changed []string, did, didNot string) {
	ch := map[string]bool{}
	for _, c := range changed {
		ch[c] = true
	}
	seen := map[string]bool{}
	for _, c := range asked {
		if seen[c] {
			continue
		}
		seen[c] = true
		if ch[c] {
			fmt.Fprintf(w, "%s: %s\n", did, show(c))
		} else {
			fmt.Fprintf(w, "%s: %s\n", didNot, show(c))
		}
	}
}

// show returns an app name fit for a terminal: names apps set themselves
// may hold escape sequences, so odd ones are Go-quoted.
func show(class string) string {
	if exclude.Valid(class) != nil || !utf8.ValidString(class) ||
		strings.ContainsFunc(class, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return fmt.Sprintf("%q", class)
	}
	return class
}

func usageError(w io.Writer, msg string) int {
	fmt.Fprintf(w, "gnome-restore: %s\n", msg)
	printUsage(w)
	return 2
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "usage: gnome-restore [-debug] [-state file]   run the daemon (the systemd user service does)")
	fmt.Fprintln(w, "       gnome-restore COMMAND [APP...]")
	names := make([]string, 0, len(commands))
	for n := range commands {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(w, "  %-8s %s\n", n, commands[n])
	}
	fmt.Fprintln(w, "APP is a window's wm_class as 'gnome-restore windows' shows it.")
}

// realEnv connects to the session bus only when a command needs it.
func realEnv(stdout, stderr io.Writer) (env, error) {
	p, err := exclude.DefaultPath()
	if err != nil {
		return env{}, err
	}
	return env{
		stdout:      stdout,
		stderr:      stderr,
		excludePath: p,
		list: func(ctx context.Context) (window.Snapshot, error) {
			c, err := shell.Connect()
			if err != nil {
				return window.Snapshot{}, err
			}
			defer c.Close()
			return c.List(ctx)
		},
	}, nil
}
