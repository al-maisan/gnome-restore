// SPDX-License-Identifier: GPL-2.0-or-later

// Package shell talks to the gnome-restore extension over the session bus.
package shell

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/godbus/dbus/v5"

	"github.com/al-maisan/gnome-restore/internal/window"
)

const (
	busName    = "io.github.almaisan.GnomeRestore"
	objectPath = "/io/github/almaisan/GnomeRestore"
	iface      = busName
	shellName  = "org.gnome.Shell"
	smPath     = "/org/gnome/SessionManager"
	busDaemon  = "org.freedesktop.DBus"
	busPath    = "/org/freedesktop/DBus"
	smIface    = "org.gnome.SessionManager"
	// maxReply bounds the JSON we are willing to parse.
	maxReply = 4 << 20
)

// Client is a session bus connection to the extension.
type Client struct {
	conn *dbus.Conn
	obj  dbus.BusObject
}

// Connect opens a private session bus connection.
func Connect() (*Client, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("session bus: %w", err)
	}
	return &Client{conn: conn, obj: conn.Object(busName, objectPath)}, nil
}

// Close closes the connection.
func (c *Client) Close() error { return c.conn.Close() }

// ErrNotShell means another process than gnome-shell owns the extension's
// bus name; it is not talked to.
var ErrNotShell = errors.New(busName + " is not owned by gnome-shell")

// Ready reports whether the extension is enabled and on the bus, owned by
// gnome-shell's connection.
func (c *Client) Ready(ctx context.Context) (bool, error) {
	ext, err := c.owner(ctx, busName)
	if err != nil {
		return false, err
	}
	sh, err := c.owner(ctx, shellName)
	if err != nil {
		return false, err
	}
	if err := sameOwner(ext, sh); err != nil {
		return false, err
	}
	return true, nil
}

func (c *Client) owner(ctx context.Context, name string) (string, error) {
	var o string
	err := c.conn.BusObject().CallWithContext(ctx, busDaemon+".GetNameOwner", 0, name).Store(&o)
	return o, err
}

// sameOwner checks that the extension's name owner <ext> is gnome-shell's
// <sh>.
func sameOwner(ext, sh string) error {
	if ext == "" || ext != sh {
		return fmt.Errorf("%w (owner %q, gnome-shell %q)", ErrNotShell, ext, sh)
	}
	return nil
}

// ShellPID returns gnome-shell's PID; it changes with every login.
func (c *Client) ShellPID(ctx context.Context) (uint32, error) {
	var pid uint32
	err := c.conn.BusObject().CallWithContext(ctx, busDaemon+".GetConnectionUnixProcessID", 0, shellName).Store(&pid)
	return pid, err
}

// SessionOver returns a channel that is closed when gnome-session starts
// ending the session (logout, shutdown, reboot). gnome-session emits the
// signal before apps are stopped and needs no reply, so a stuck daemon
// cannot delay a logout. Only the current owner of org.gnome.SessionManager
// is listened to, so another process cannot fake the signal; the owner is
// followed, so gnome-session may also appear on the bus later.
func (c *Client) SessionOver(ctx context.Context) (<-chan struct{}, error) {
	// Subscribe before asking for the owner, so no change is missed.
	if err := c.conn.AddMatchSignal(
		dbus.WithMatchSender(busDaemon),
		dbus.WithMatchObjectPath(busPath),
		dbus.WithMatchInterface(busDaemon),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, smIface),
	); err != nil {
		return nil, fmt.Errorf("subscribe to NameOwnerChanged: %w", err)
	}
	if err := c.conn.AddMatchSignal(
		dbus.WithMatchSender(smIface),
		dbus.WithMatchObjectPath(smPath),
		dbus.WithMatchInterface(smIface),
		dbus.WithMatchMember("SessionOver"),
	); err != nil {
		return nil, fmt.Errorf("subscribe to SessionOver: %w", err)
	}
	sigs := make(chan *dbus.Signal, 32)
	c.conn.Signal(sigs)
	var owner string // "" while gnome-session is not on the bus
	if err := c.conn.BusObject().CallWithContext(ctx, busDaemon+".GetNameOwner", 0, smIface).Store(&owner); err != nil {
		owner = ""
	}
	over := make(chan struct{})
	go func() {
		watchSessionOver(owner, sigs)
		close(over)
		c.conn.RemoveSignal(sigs)
	}()
	return over, nil
}

// watchSessionOver returns once the owner of org.gnome.SessionManager, as
// <owner> starts and NameOwnerChanged updates it, emits SessionOver, or when
// <sigs> is closed.
func watchSessionOver(owner string, sigs <-chan *dbus.Signal) {
	for sig := range sigs {
		switch {
		case sig.Sender == busDaemon && sig.Path == busPath && sig.Name == busDaemon+".NameOwnerChanged":
			if len(sig.Body) == 3 {
				name, _ := sig.Body[0].(string)
				if newOwner, ok := sig.Body[2].(string); ok && name == smIface {
					owner = newOwner
				}
			}
		case owner != "" && sig.Sender == owner && sig.Path == smPath && sig.Name == smIface+".SessionOver":
			return
		}
	}
}

// List returns all normal windows and the workspace mode.
func (c *Client) List(ctx context.Context) (window.Snapshot, error) {
	var reply string
	if err := c.obj.CallWithContext(ctx, iface+".List", 0).Store(&reply); err != nil {
		return window.Snapshot{}, err
	}
	if len(reply) > maxReply {
		return window.Snapshot{}, fmt.Errorf("List reply too large (%d bytes)", len(reply))
	}
	var snap window.Snapshot
	if err := json.Unmarshal([]byte(reply), &snap); err != nil {
		return window.Snapshot{}, fmt.Errorf("List reply: %w", err)
	}
	return snap, nil
}

// Place moves window id to g.
func (c *Client) Place(ctx context.Context, id string, g window.Geometry) error {
	if err := g.Validate(); err != nil {
		return err
	}
	data, err := json.Marshal(g)
	if err != nil {
		return err
	}
	return c.obj.CallWithContext(ctx, iface+".Place", 0, id, string(data)).Err
}
