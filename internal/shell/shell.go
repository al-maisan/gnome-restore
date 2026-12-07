// SPDX-License-Identifier: GPL-2.0-or-later

// Package shell talks to the gnome-restore extension over the session bus.
package shell

import (
	"context"
	"encoding/json"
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

// Ready reports whether the extension is enabled and on the bus.
func (c *Client) Ready(ctx context.Context) (bool, error) {
	var ok bool
	err := c.conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.NameHasOwner", 0, busName).Store(&ok)
	return ok, err
}

// ShellPID returns gnome-shell's PID; it changes with every login.
func (c *Client) ShellPID(ctx context.Context) (uint32, error) {
	var pid uint32
	err := c.conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetConnectionUnixProcessID", 0, shellName).Store(&pid)
	return pid, err
}

// SessionOver returns a channel that is closed when gnome-session starts
// ending the session (logout, shutdown, reboot). gnome-session emits the
// signal before apps are stopped and needs no reply, so a stuck daemon
// cannot delay a logout. Only the current owner of org.gnome.SessionManager
// is listened to, so another process cannot fake the signal.
func (c *Client) SessionOver(ctx context.Context) (<-chan struct{}, error) {
	var owner string
	if err := c.conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, smIface).Store(&owner); err != nil {
		return nil, fmt.Errorf("gnome-session not on the session bus: %w", err)
	}
	if err := c.conn.AddMatchSignal(
		dbus.WithMatchSender(smIface),
		dbus.WithMatchObjectPath(smPath),
		dbus.WithMatchInterface(smIface),
		dbus.WithMatchMember("SessionOver"),
	); err != nil {
		return nil, fmt.Errorf("subscribe to SessionOver: %w", err)
	}
	sigs := make(chan *dbus.Signal, 8)
	c.conn.Signal(sigs)
	over := make(chan struct{})
	go func() {
		for sig := range sigs {
			if sig.Sender == owner && sig.Path == smPath && sig.Name == smIface+".SessionOver" {
				close(over)
				c.conn.RemoveSignal(sigs)
				return
			}
		}
	}()
	return over, nil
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
