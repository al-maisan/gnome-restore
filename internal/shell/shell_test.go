// SPDX-License-Identifier: GPL-2.0-or-later

package shell

import (
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func ownerChanged(old, new string) *dbus.Signal {
	return &dbus.Signal{Sender: busDaemon, Path: busPath, Name: busDaemon + ".NameOwnerChanged", Body: []any{smIface, old, new}}
}

func sessionOver(sender string) *dbus.Signal {
	return &dbus.Signal{Sender: sender, Path: smPath, Name: smIface + ".SessionOver"}
}

// ends reports whether watchSessionOver returns on <sigs>, given <owner>.
func ends(owner string, sigs ...*dbus.Signal) bool {
	ch := make(chan *dbus.Signal, len(sigs))
	for _, s := range sigs {
		ch <- s
	}
	done := make(chan struct{})
	go func() { watchSessionOver(owner, ch); close(done) }()
	select {
	case <-done:
		return true
	case <-time.After(100 * time.Millisecond):
		return false
	}
}

func TestWatchSessionOver(t *testing.T) {
	cases := []struct {
		name  string
		owner string
		sigs  []*dbus.Signal
		want  bool
	}{
		{"from the owner", ":1.5", []*dbus.Signal{sessionOver(":1.5")}, true},
		{"from another process", ":1.5", []*dbus.Signal{sessionOver(":1.9")}, false},
		{"no owner yet", "", []*dbus.Signal{sessionOver(":1.9")}, false},
		{"empty sender while there is no owner", "", []*dbus.Signal{sessionOver("")}, false},
		{"owner appears later", "", []*dbus.Signal{ownerChanged("", ":1.7"), sessionOver(":1.7")}, true},
		{"old owner after a change", ":1.5", []*dbus.Signal{ownerChanged(":1.5", ":1.7"), sessionOver(":1.5")}, false},
		{"owner gone", ":1.5", []*dbus.Signal{ownerChanged(":1.5", ""), sessionOver(":1.5")}, false},
		{"NameOwnerChanged from a fake sender", "", []*dbus.Signal{
			{Sender: ":1.9", Path: busPath, Name: busDaemon + ".NameOwnerChanged", Body: []any{smIface, "", ":1.9"}},
			sessionOver(":1.9")}, false},
		{"another name changed owner", "", []*dbus.Signal{
			{Sender: busDaemon, Path: busPath, Name: busDaemon + ".NameOwnerChanged", Body: []any{"org.example", "", ":1.9"}},
			sessionOver(":1.9")}, false},
		{"malformed NameOwnerChanged", ":1.5", []*dbus.Signal{
			{Sender: busDaemon, Path: busPath, Name: busDaemon + ".NameOwnerChanged", Body: []any{smIface}},
			sessionOver(":1.5")}, true},
		{"wrong path", ":1.5", []*dbus.Signal{{Sender: ":1.5", Path: "/x", Name: smIface + ".SessionOver"}}, false},
	}
	for _, c := range cases {
		if got := ends(c.owner, c.sigs...); got != c.want {
			t.Errorf("%s: ended %v, want %v", c.name, got, c.want)
		}
	}
}

func TestWatchSessionOverEndsWhenClosed(t *testing.T) {
	ch := make(chan *dbus.Signal)
	close(ch)
	watchSessionOver(":1.5", ch) // must return
}

func TestExports(t *testing.T) {
	for _, c := range []struct {
		name, data string
		want, err  bool
	}{
		{"exported", `<node><interface name="org.freedesktop.DBus.Properties"/><interface name="io.github.almaisan.GnomeRestore"><method name="List"/></interface></node>`, true, false},
		{"with doctype", `<!DOCTYPE node PUBLIC "-//freedesktop//DTD D-BUS Object Introspection 1.0//EN" "http://www.freedesktop.org/standards/dbus/1.0/introspect.dtd">
<node><interface name="io.github.almaisan.GnomeRestore"/></node>`, true, false},
		{"not exported", `<node><interface name="org.freedesktop.DBus.Peer"/></node>`, false, false},
		{"only a child node", `<node><node name="io"/></node>`, false, false},
		{"garbage", `<node`, false, true},
		{"too large", "<node>" + strings.Repeat(" ", maxReply) + "</node>", false, true},
	} {
		got, err := exports(c.data)
		if got != c.want || (err != nil) != c.err {
			t.Errorf("%s: got %v, %v", c.name, got, err)
		}
	}
}
