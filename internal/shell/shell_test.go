// SPDX-License-Identifier: GPL-2.0-or-later

package shell

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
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

func TestShellExe(t *testing.T) {
	for _, c := range []struct {
		exe, path   string
		deleted, ok bool
	}{
		{"/usr/bin/gnome-shell", "/usr/bin/gnome-shell", false, true},
		{"/usr/bin/gnome-shell (deleted)", "/usr/bin/gnome-shell", true, true},
		{"/usr/bin/python3.14", "", false, false},
		{"/tmp/gnome-shell/evil", "", false, false},
		{"/usr/libexec/gnome-shell-calendar-server", "", false, false},
		{"/usr/bin/gnome-shell (deleted) (deleted)", "", true, false},
		{"", "", false, false},
	} {
		path, deleted, ok := shellExe(c.exe)
		if ok != c.ok || ok && (path != c.path || deleted != c.deleted) {
			t.Errorf("shellExe(%q) = %q, %v, %v", c.exe, path, deleted, ok)
		}
	}
}

func TestSameExe(t *testing.T) {
	// Nlink is uint64 on amd64 but uint32 on arm64: set it from constants only.
	file := func(dev, ino uint64, linked bool, uid, perm uint32) *syscall.Stat_t {
		st := &syscall.Stat_t{Dev: dev, Ino: ino, Uid: uid, Mode: syscall.S_IFREG | perm}
		if linked {
			st.Nlink = 1
		}
		return st
	}
	cur := file(1, 100, true, 0, 0o755)
	for _, c := range []struct {
		name    string
		run     *syscall.Stat_t
		deleted bool
		ok      bool
	}{
		{"same inode", file(1, 100, true, 0, 0o755), false, true},
		{"different inode", file(1, 200, true, 0, 0o755), false, false},
		{"different dev", file(2, 100, true, 0, 0o755), false, false},
		{"deleted, unlinked, root, 0755", file(1, 300, false, 0, 0o755), true, true},
		{"deleted, still linked", file(1, 300, true, 0, 0o755), true, false},
		{"deleted, user-owned", file(1, 300, false, 1000, 0o755), true, false},
		{"deleted, group-writable", file(1, 300, false, 0, 0o775), true, false},
		{"deleted, not a regular file", &syscall.Stat_t{Mode: syscall.S_IFDIR | 0o755}, true, false},
	} {
		if err := sameExe(c.run, cur, c.deleted); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// A process can mount any binary over /usr/bin/gnome-shell in its own mount
// namespace; its /proc/PID/exe link then reads /usr/bin/gnome-shell.
func TestExeIsShellRefusesBindMount(t *testing.T) {
	const sh = "/usr/bin/gnome-shell"
	bwrap, err := exec.LookPath("bwrap")
	sleep, err2 := exec.LookPath("sleep")
	if _, err3 := os.Stat(sh); err != nil || err2 != nil || err3 != nil {
		t.Skip("needs bwrap, sleep and " + sh)
	}
	cmd := exec.Command(bwrap, "--die-with-parent", "--dev-bind", "/", "/", "--ro-bind", sleep, sh, sh, "30")
	if err := cmd.Start(); err != nil {
		t.Skip("bwrap: ", err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	t.Cleanup(func() { cmd.Process.Kill(); <-done })
	// bwrap runs the command as its child
	var proc string
	for deadline := time.Now().Add(5 * time.Second); proc == "" && time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		select {
		case <-done:
			t.Skip("bwrap is not usable here")
		default:
		}
		kids, _ := os.ReadFile(fmt.Sprintf("/proc/%d/task/%d/children", cmd.Process.Pid, cmd.Process.Pid))
		for _, k := range strings.Fields(string(kids)) {
			if link, _ := os.Readlink("/proc/" + k + "/exe"); link == sh {
				proc = "/proc/" + k + "/exe"
			}
		}
	}
	if proc == "" {
		t.Skip("bwrap child not found")
	}
	err = exeIsShell(proc)
	if err == nil || !strings.Contains(err.Error(), "not the file at its path") {
		t.Fatalf("bind-mounted %s accepted: %v", sleep, err)
	}
}

// fakeInfo is an lstat result.
type fakeInfo struct {
	mode fs.FileMode
	uid  uint32
}

func (f fakeInfo) Name() string       { return "" }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return &syscall.Stat_t{Uid: f.uid} }

func TestTrustedPath(t *testing.T) {
	dir, file := fakeInfo{fs.ModeDir | 0o755, 0}, fakeInfo{0o755, 0}
	tree := func(over map[string]fakeInfo) func(string) (fs.FileInfo, error) {
		m := map[string]fakeInfo{"/": dir, "/usr": dir, "/usr/bin": dir, "/usr/bin/gnome-shell": file}
		for k, v := range over {
			m[k] = v
		}
		return func(p string) (fs.FileInfo, error) {
			if fi, ok := m[p]; ok {
				return fi, nil
			}
			return nil, fs.ErrNotExist
		}
	}
	const sh = "/usr/bin/gnome-shell"
	for _, c := range []struct {
		name, path string
		over       map[string]fakeInfo
		ok         bool
	}{
		{"root-owned", sh, nil, true},
		{"read-only dirs", sh, map[string]fakeInfo{"/": {fs.ModeDir | 0o555, 0}}, true},
		{"user-owned file", sh, map[string]fakeInfo{sh: {0o755, 1000}}, false},
		{"user-owned dir in the chain", sh, map[string]fakeInfo{"/usr": {fs.ModeDir | 0o755, 1000}}, false},
		{"group-writable dir", sh, map[string]fakeInfo{"/usr/bin": {fs.ModeDir | 0o775, 0}}, false},
		{"world-writable file", sh, map[string]fakeInfo{sh: {0o757, 0}}, false},
		{"world-writable sticky root dir", sh, map[string]fakeInfo{"/": {fs.ModeDir | fs.ModeSticky | 0o777, 0}}, false},
		{"symlink file", sh, map[string]fakeInfo{sh: {fs.ModeSymlink | 0o777, 0}}, false},
		{"symlink in the chain", sh, map[string]fakeInfo{"/usr/bin": {fs.ModeSymlink | 0o777, 0}}, false},
		{"non-regular file", sh, map[string]fakeInfo{sh: {fs.ModeNamedPipe | 0o755, 0}}, false},
		{"file is a dir", sh, map[string]fakeInfo{sh: dir}, false},
		{"missing (deleted, not replaced)", "/usr/bin/gone/gnome-shell", nil, false},
		{"relative path", "usr/bin/gnome-shell", nil, false},
		{"not clean", "/usr/bin/../bin/gnome-shell", nil, false},
		{"empty", "", nil, false},
	} {
		if err := trustedPath(c.path, tree(c.over)); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestTrustedPathOnDisk(t *testing.T) {
	self, err := os.Readlink("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	if err := trustedPath(self, os.Lstat); err == nil {
		t.Errorf("the test binary %s is trusted", self)
	}
	for _, p := range []string{"/usr/bin/env", "/bin/env"} {
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			continue
		}
		if err := trustedPath(real, os.Lstat); err != nil {
			t.Errorf("%s: %v", real, err)
		}
		return
	}
	t.Skip("no env binary")
}

func TestPinResolve(t *testing.T) {
	ctx := context.Background()
	trustOnly := func(ok string) func(context.Context, string) error {
		return func(_ context.Context, name string) error {
			if name != ok {
				return errors.New("not gnome-shell")
			}
			return nil
		}
	}
	type step struct {
		owner    string
		ownerErr error
		name     string
		replaced bool
		err      bool
	}
	noOwner := errors.New("no owner")
	for _, c := range []struct {
		name  string
		steps []step
	}{
		{"pins the first trusted owner", []step{{":1.5", nil, ":1.5", false, false}, {":1.5", nil, ":1.5", false, false}}},
		{"keeps the pin when replaced, tells once", []step{
			{":1.5", nil, ":1.5", false, false},
			{":1.9", nil, ":1.5", true, false},
			{":1.9", nil, ":1.5", false, false},
			{":1.10", nil, ":1.5", false, false},
		}},
		{"keeps the pin when the name has no owner", []step{{":1.5", nil, ":1.5", false, false}, {"", noOwner, ":1.5", false, false}}},
		{"untrusted owner is not pinned", []step{{":1.9", nil, "", false, true}, {":1.5", nil, ":1.5", false, false}}},
		{"no owner yet", []step{{"", noOwner, "", false, true}, {":1.5", nil, ":1.5", false, false}}},
	} {
		p := pin{trusted: trustOnly(":1.5")}
		for i, s := range c.steps {
			name, replaced, err := p.resolve(ctx, s.owner, s.ownerErr)
			if name != s.name || replaced != s.replaced || (err != nil) != s.err {
				t.Errorf("%s, step %d: got %q, %v, %v", c.name, i, name, replaced, err)
			}
		}
	}
}

// fakeExt is a process's object at the extension's path.
type fakeExt string

func (f fakeExt) List() (string, *dbus.Error) {
	return `{"windows":[{"id":"1","wm_class":"` + string(f) + `"}]}`, nil
}

// privateBus starts a dbus-daemon of its own, so the user's session bus is
// never touched, and returns its address.
func privateBus(t *testing.T) string {
	t.Helper()
	path, err := exec.LookPath("dbus-daemon")
	if err != nil {
		if os.Getenv("GR_REQUIRE_BUS") != "" {
			t.Fatal("no dbus-daemon, and GR_REQUIRE_BUS is set")
		}
		t.Skip("no dbus-daemon")
	}
	cmd := exec.Command(path, "--session", "--nofork", "--print-address=1", "--address=unix:dir="+t.TempDir())
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(addr)
}

// fakeShell claims org.gnome.Shell with <flags> and exports the extension.
func fakeShell(t *testing.T, addr, class string, flags dbus.RequestNameFlags) *dbus.Conn {
	t.Helper()
	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := conn.Export(fakeExt(class), objectPath, iface); err != nil {
		t.Fatal(err)
	}
	node := &introspect.Node{Interfaces: []introspect.Interface{{Name: iface}}}
	if err := conn.Export(introspect.NewIntrospectable(node), objectPath, "org.freedesktop.DBus.Introspectable"); err != nil {
		t.Fatal(err)
	}
	if r, err := conn.RequestName(shellName, flags); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("RequestName: %v %v", r, err)
	}
	return conn
}

func listClass(t *testing.T, c *Client) (string, error) {
	t.Helper()
	snap, err := c.List(context.Background())
	if err != nil {
		return "", err
	}
	if len(snap.Windows) != 1 {
		t.Fatalf("windows: %+v", snap.Windows)
	}
	return snap.Windows[0].Class, nil
}

func TestClientKeepsGnomeShellWhenReplaced(t *testing.T) {
	addr := privateBus(t)
	ctx := context.Background()
	real := fakeShell(t, addr, "REAL", dbus.NameFlagAllowReplacement) // as gnome-shell does

	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	c := newClient(conn)
	defer c.Close()
	c.pin.trusted = func(context.Context, string) error { return nil } // the fakes are not gnome-shell
	var replaced []string
	c.OnReplaced = func(pinned, owner string) { replaced = append(replaced, pinned+">"+owner) }

	if ok, err := c.Ready(ctx); !ok || err != nil {
		t.Fatalf("Ready: %v %v", ok, err)
	}
	if got, err := listClass(t, c); got != "REAL" || err != nil {
		t.Fatalf("List: %q %v", got, err)
	}

	impostor := fakeShell(t, addr, "IMPOSTOR", dbus.NameFlagReplaceExisting)
	if owner, _ := c.owner(ctx, shellName); owner != impostor.Names()[0] {
		t.Fatalf("not replaced: owner %s", owner)
	}
	for range 2 {
		if got, err := listClass(t, c); got != "REAL" || err != nil {
			t.Fatalf("List after replace: %q %v", got, err)
		}
	}
	if len(replaced) != 1 || replaced[0] != real.Names()[0]+">"+impostor.Names()[0] {
		t.Fatalf("OnReplaced: %v", replaced)
	}

	// a fresh client (the CLI) checks the owner's binary: the impostor is
	// this test, not gnome-shell
	cliConn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	cli := newClient(cliConn)
	defer cli.Close()
	if _, err := listClass(t, cli); err == nil || !strings.Contains(err.Error(), "not gnome-shell") {
		t.Fatalf("CLI trusted the impostor: %v", err)
	}

	// gnome-shell gone: calls fail rather than follow the new owner
	real.Close()
	if got, err := listClass(t, c); err == nil {
		t.Fatalf("List after gnome-shell left: %q", got)
	}
}
