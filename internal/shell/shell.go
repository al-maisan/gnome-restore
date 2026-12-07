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

// List returns all normal windows.
func (c *Client) List(ctx context.Context) ([]window.Window, error) {
	var reply string
	if err := c.obj.CallWithContext(ctx, iface+".List", 0).Store(&reply); err != nil {
		return nil, err
	}
	if len(reply) > maxReply {
		return nil, fmt.Errorf("List reply too large (%d bytes)", len(reply))
	}
	var wins []window.Window
	if err := json.Unmarshal([]byte(reply), &wins); err != nil {
		return nil, fmt.Errorf("List reply: %w", err)
	}
	return wins, nil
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
