// SPDX-License-Identifier: GPL-2.0-or-later

// Package shell talks to the gnome-restore extension over the session bus.
package shell

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"

	"github.com/al-maisan/gnome-restore/internal/window"
)

const (
	objectPath = "/io/github/almaisan/GnomeRestore"
	iface      = "io.github.almaisan.GnomeRestore"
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
	// OnReplaced is told once when org.gnome.Shell gets another owner than
	// the pinned one. nil: not told.
	OnReplaced func(pinned, owner string)

	conn *dbus.Conn
	mu   sync.Mutex
	pin  pin
}

// Connect opens a private session bus connection.
func Connect() (*Client, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("session bus: %w", err)
	}
	return newClient(conn), nil
}

func newClient(conn *dbus.Conn) *Client {
	c := &Client{conn: conn}
	c.pin.trusted = c.isShell
	return c
}

// Close closes the connection.
func (c *Client) Close() error { return c.conn.Close() }

// Ready reports whether the extension's object is exported on gnome-shell's
// connection.
func (c *Client) Ready(ctx context.Context) (bool, error) {
	obj, err := c.extension(ctx)
	if err != nil {
		return false, err
	}
	var data string
	if err := obj.CallWithContext(ctx, "org.freedesktop.DBus.Introspectable.Introspect", 0).Store(&data); err != nil {
		return false, err
	}
	return exports(data)
}

// exports reports whether introspection <data> lists the extension's
// interface.
func exports(data string) (bool, error) {
	if len(data) > maxReply {
		return false, fmt.Errorf("introspect reply too large (%d bytes)", len(data))
	}
	var n introspect.Node
	if err := xml.Unmarshal([]byte(data), &n); err != nil {
		return false, fmt.Errorf("introspect reply: %w", err)
	}
	for _, i := range n.Interfaces {
		if i.Name == iface {
			return true, nil
		}
	}
	return false, nil
}

// extension returns the extension's object on gnome-shell's own connection.
// The extension's well-known name is never used: any process of the user
// can take it, e.g. while the screen is locked and the extension is off.
func (c *Client) extension(ctx context.Context) (dbus.BusObject, error) {
	name, err := c.shell(ctx)
	if err != nil {
		return nil, err
	}
	return c.conn.Object(name, objectPath), nil
}

// shell returns gnome-shell's unique connection name, pinned on first use.
func (c *Client) shell(ctx context.Context) (string, error) {
	owner, err := c.owner(ctx, shellName)
	c.mu.Lock()
	defer c.mu.Unlock()
	name, replaced, err := c.pin.resolve(ctx, owner, err)
	if replaced && c.OnReplaced != nil {
		c.OnReplaced(name, owner)
	}
	return name, err
}

// pin keeps the first trusted owner of org.gnome.Shell for the client's
// life. gnome-shell lets any process replace it as the owner
// (ALLOW_REPLACEMENT), and unique names are never reused, so a pinned name
// stays gnome-shell's; once gnome-shell is gone, calls to it just fail.
type pin struct {
	trusted func(ctx context.Context, name string) error
	name    string
	warned  bool
}

// resolve returns the name to call, given the current <owner> of
// org.gnome.Shell (or the error looking it up). replaced is true the first
// time the owner differs from the pinned name.
func (p *pin) resolve(ctx context.Context, owner string, ownerErr error) (name string, replaced bool, err error) {
	if p.name != "" {
		if ownerErr == nil && owner != p.name && !p.warned {
			p.warned, replaced = true, true
		}
		return p.name, replaced, nil
	}
	if ownerErr != nil {
		return "", false, fmt.Errorf("gnome-shell not on the session bus: %w", ownerErr)
	}
	if err := p.trusted(ctx, owner); err != nil {
		return "", false, err
	}
	p.name = owner
	return owner, false, nil
}

// isShell checks that connection <name> belongs to a gnome-shell process.
func (c *Client) isShell(ctx context.Context, name string) error {
	pid, err := c.pid(ctx, name)
	if err != nil {
		return err
	}
	exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return fmt.Errorf("%s owner %s: %w", shellName, name, err)
	}
	if !shellExe(exe) {
		return fmt.Errorf("%s owner %s is %q, not gnome-shell", shellName, name, exe)
	}
	return nil
}

// shellExe reports whether <exe>, a /proc/PID/exe link, is gnome-shell. A
// binary replaced by an upgrade reads "<path> (deleted)".
func shellExe(exe string) bool {
	return filepath.Base(strings.TrimSuffix(exe, " (deleted)")) == "gnome-shell"
}

func (c *Client) pid(ctx context.Context, name string) (uint32, error) {
	var pid uint32
	err := c.conn.BusObject().CallWithContext(ctx, busDaemon+".GetConnectionUnixProcessID", 0, name).Store(&pid)
	return pid, err
}

func (c *Client) owner(ctx context.Context, name string) (string, error) {
	var o string
	err := c.conn.BusObject().CallWithContext(ctx, busDaemon+".GetNameOwner", 0, name).Store(&o)
	return o, err
}

// ShellPID returns gnome-shell's PID; it changes with every login.
func (c *Client) ShellPID(ctx context.Context) (uint32, error) {
	name, err := c.shell(ctx)
	if err != nil {
		return 0, err
	}
	return c.pid(ctx, name)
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
	obj, err := c.extension(ctx)
	if err != nil {
		return window.Snapshot{}, err
	}
	var reply string
	if err := obj.CallWithContext(ctx, iface+".List", 0).Store(&reply); err != nil {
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
	obj, err := c.extension(ctx)
	if err != nil {
		return err
	}
	return obj.CallWithContext(ctx, iface+".Place", 0, id, string(data)).Err
}
