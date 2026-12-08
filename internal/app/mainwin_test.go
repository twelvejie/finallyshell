package app

import (
	"testing"

	"finallyshell/internal/config"

	"github.com/egoist/mygo/ui"
)

// Two main windows of one app each show their own sessions, the one
// selected in them, and their own bottom panel.
func TestMainWindowsKeepTheirOwnState(t *testing.T) {
	a, _ := testApp(t)
	first := a.wins[0]
	second := newMainWin()
	a.wins = append(a.wins, second)

	web := newSession(&config.Host{ID: "web", Name: "web-1", Addr: "10.0.0.1", User: "root"})
	db := newSession(&config.Host{ID: "db", Name: "db-1", Addr: "10.0.0.2", User: "postgres"})
	cache := newSession(&config.Host{ID: "cache", Name: "cache-1", Addr: "10.0.0.3", User: "redis"})
	first.sessions, first.active = []*Session{web}, 0
	second.sessions, second.active = []*Session{db, cache}, 1
	second.bottomTab = tabTransfers

	one := ui.NewTester(a.viewOf(first), 1280, 820)
	two := ui.NewTester(a.viewOf(second), 1280, 820)
	one.Frame()
	two.Frame()

	if _, ok := one.Find("web-1"); !ok {
		t.Error("the first window does not list its session")
	}
	if _, ok := one.Find("db-1"); ok {
		t.Error("the first window lists the second's session")
	}
	for _, name := range []string{"db-1", "cache-1"} {
		if _, ok := two.Find(name); !ok {
			t.Errorf("the second window does not list %s", name)
		}
	}
	if _, ok := two.Find("web-1"); ok {
		t.Error("the second window lists the first's session")
	}

	// Outside a view, the first window is the one in use.
	if a.mainWin != first || a.current() != web {
		t.Errorf("in use outside a view: window %p, session %v", a.mainWin, a.current())
	}
	a.in(second, func() {
		if a.current() != cache || a.bottomTab != tabTransfers {
			t.Errorf("the second window: session %v, tab %d", a.current(), a.bottomTab)
		}
	})
	if first.bottomTab != tabFiles {
		t.Errorf("the first window's tab = %d", first.bottomTab)
	}

	// What means every session goes over both windows; a window's list
	// counts its own.
	if n := len(a.everySession()); n != 3 {
		t.Errorf("everySession has %d, want 3", n)
	}
	if n := a.sessionCount(); n != 1 {
		t.Errorf("sessionCount = %d, want 1", n)
	}
	a.in(second, func() {
		if n := a.sessionCount(); n != 2 {
			t.Errorf("the second window's sessionCount = %d, want 2", n)
		}
	})
	if !a.isOpen(db) || a.winOf(db) != second || a.winOf(web) != first {
		t.Error("winOf does not find the sessions' windows")
	}

	// A session closes in its own window, whichever is in use.
	a.closeSession(cache)
	if len(second.sessions) != 1 || second.active != 0 || len(first.sessions) != 1 || first.active != 0 {
		t.Errorf("after closing: second %d rows, active %d; first %d rows, active %d",
			len(second.sessions), second.active, len(first.sessions), first.active)
	}
	if a.isOpen(cache) {
		t.Error("the closed session is still open")
	}
}

// What waits for an answer to go on in a window, as a session to open
// once its password is read, runs in that window, and not at all once
// the window has closed.
func TestResumeInClosedWindow(t *testing.T) {
	a, _ := testApp(t)
	second := newMainWin()
	a.wins = append(a.wins, second)
	h := &config.Host{ID: "web", Name: "web-1", Addr: "10.0.0.1", User: "root"}
	open := a.resumeIn(second, func() {
		if a.mainWin != second {
			t.Error("not in the window that asked")
		}
		a.sessions = append(a.sessions, newSession(h))
	})
	open()
	if len(second.sessions) != 1 || len(a.wins[0].sessions) != 0 {
		t.Fatalf("rows: second %d, first %d", len(second.sessions), len(a.wins[0].sessions))
	}
	a.wins = a.wins[:1] // the window closed
	open()
	if len(second.sessions) != 1 || len(a.everySession()) != 0 {
		t.Errorf("a session opened in a closed window: %d rows there, %d in the app", len(second.sessions), len(a.everySession()))
	}
}
