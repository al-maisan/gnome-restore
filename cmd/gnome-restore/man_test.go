// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"flag"
	"os"
	"strings"
	"testing"
)

// Every flag is documented in the man page.
func TestManPageDocumentsFlags(t *testing.T) {
	b, err := os.ReadFile("../../gnome-restore.1")
	if err != nil {
		t.Fatal(err)
	}
	man := string(b)
	flags(&options{}).VisitAll(func(f *flag.Flag) {
		if !strings.Contains(man, `.B \-`+f.Name) && !strings.Contains(man, `.BI \-`+f.Name) {
			t.Errorf("flag -%s is not documented in gnome-restore.1", f.Name)
		}
	})
}

// Every command is documented in the man page, as a .TP entry.
func TestManPageDocumentsCommands(t *testing.T) {
	b, err := os.ReadFile("../../gnome-restore.1")
	if err != nil {
		t.Fatal(err)
	}
	man := string(b)
	for name := range commands {
		if !strings.Contains(man, ".TP\n.B "+name+"\n") && !strings.Contains(man, ".TP\n.BI "+name+" ") {
			t.Errorf("command %s is not documented in gnome-restore.1", name)
		}
	}
}
