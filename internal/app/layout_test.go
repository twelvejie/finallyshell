package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"finallyshell/internal/config"
)

// The arrangements possible are those with every block in a place it
// may take, one each: the panel under the terminal with the monitor and
// the session list in any two of the four column places (12), or the
// panel in one of the right column's places with them in two of the
// other three (6 + 6). None has the panel on the left or the monitor or
// the session list under the terminal.
func TestReachableArrangements(t *testing.T) {
	all := reachableArrangements()
	if len(all) != 24 {
		t.Fatalf("%d arrangements: %v", len(all), all)
	}
	seen := map[arrangement]bool{}
	for _, l := range all {
		if seen[l] {
			t.Errorf("%v twice", l)
		}
		seen[l] = true
		if column(l[blockPanel]) == -1 || l[blockMonitor] == slotUnderTerminal || l[blockSessions] == slotUnderTerminal {
			t.Errorf("%v: a block where it may not be", l)
		}
	}
	// Every combination of places that is not listed is not valid.
	n := 0
	for _, m := range allSlots {
		for _, s := range allSlots {
			for _, p := range allSlots {
				l := arrangement{m, s, p}
				if l.valid() != seen[l] {
					t.Errorf("%v: valid %v, listed %v", l, l.valid(), seen[l])
				}
				n++
			}
		}
	}
	if n != 125 {
		t.Fatalf("%d combinations", n)
	}
	for _, p := range layoutPresets {
		if !seen[p.l] {
			t.Errorf("preset %q %v is not possible", p.name(), p.l)
		}
	}
}

// From every arrangement, moving any block to any place gives an
// arrangement that is possible: the block there when it may take it,
// with the block in the way in the mover's old place, or, where it may
// not go, in its first free place; nothing at all when the mover may
// not take the place. So every arrangement reaches every other, and no
// other.
func TestPlaceEveryMove(t *testing.T) {
	for _, l := range reachableArrangements() {
		for b := range blockCount {
			for _, s := range allSlots {
				got := l.place(b, s)
				name := fmt.Sprintf("%v: block %d to %s", l, b, s)
				if !got.valid() {
					t.Fatalf("%s: %v is not possible", name, got)
				}
				if !allows(b, s) {
					if got != l {
						t.Errorf("%s: %v, want no change", name, got)
					}
					continue
				}
				if got[b] != s {
					t.Errorf("%s: the block is at %s", name, got[b])
				}
				other, taken := l.at(s)
				for o := range blockCount {
					switch {
					case o == b:
					case taken && o == other && other != b:
						want := l[b]
						if !allows(o, want) {
							// Its first place no other block holds.
							want = ""
							for _, t := range blockSlots[o] {
								if at, busy := got.at(t); !busy || at == o {
									want = t
									break
								}
							}
						}
						if got[o] != want {
							t.Errorf("%s: the block pushed out went to %s, want %s", name, got[o], want)
						}
					default:
						if got[o] != l[o] {
							t.Errorf("%s: block %d moved from %s to %s", name, o, l[o], got[o])
						}
					}
				}
			}
		}
	}
	// Every arrangement reaches every other in at most three moves, the
	// selects' and the drags' alike.
	for _, from := range reachableArrangements() {
		for _, to := range reachableArrangements() {
			if !reaches(from, to, 3) {
				t.Errorf("%v does not reach %v", from, to)
			}
		}
	}
}

// reaches reports whether from reaches to in at most n moves.
func reaches(from, to arrangement, n int) bool {
	if from == to {
		return true
	}
	if n == 0 {
		return false
	}
	for b := range blockCount {
		for _, s := range blockSlots[b] {
			if next := from.place(b, s); next != from && reaches(next, to, n-1) {
				return true
			}
		}
	}
	return false
}

// The swap and the fallback, as the issue tells them.
func TestPlaceSwapAndFallback(t *testing.T) {
	cases := []struct {
		name string
		from arrangement
		b    block
		to   config.Slot
		want arrangement
	}{
		{"session list onto the monitor: they swap", defaultArrangement, blockSessions, slotLeftTop,
			arrangement{slotLeftBottom, slotLeftTop, slotUnderTerminal}},
		{"monitor to an empty place", defaultArrangement, blockMonitor, slotRightTop,
			arrangement{slotRightTop, slotLeftBottom, slotUnderTerminal}},
		{"panel to the right", defaultArrangement, blockPanel, slotRightBottom,
			arrangement{slotLeftTop, slotLeftBottom, slotRightBottom}},
		{"monitor onto the panel on the right: the panel goes back under the terminal",
			arrangement{slotLeftTop, slotLeftBottom, slotRightTop}, blockMonitor, slotRightTop,
			arrangement{slotRightTop, slotLeftBottom, slotUnderTerminal}},
		{"panel onto the monitor on the right: they swap",
			arrangement{slotRightTop, slotLeftBottom, slotRightBottom}, blockPanel, slotRightTop,
			arrangement{slotRightBottom, slotLeftBottom, slotRightTop}},
		{"panel from under the terminal onto the session list: it goes to the first free place",
			arrangement{slotLeftTop, slotRightTop, slotUnderTerminal}, blockPanel, slotRightTop,
			arrangement{slotLeftTop, slotLeftBottom, slotRightTop}},
		{"monitor under the terminal: no change", defaultArrangement, blockMonitor, slotUnderTerminal, defaultArrangement},
		{"panel to the left: no change", defaultArrangement, blockPanel, slotLeftTop, defaultArrangement},
		{"to its own place: no change", defaultArrangement, blockSessions, slotLeftBottom, defaultArrangement},
	}
	for _, tc := range cases {
		if got := tc.from.place(tc.b, tc.to); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A block alone in its column fills it: top or bottom look the same, and
// a preset shows as pressed for either.
func TestShownArrangement(t *testing.T) {
	a := arrangement{slotRightBottom, slotLeftBottom, slotUnderTerminal}
	b := arrangement{slotRightTop, slotLeftTop, slotUnderTerminal}
	if a.shown() != b.shown() {
		t.Errorf("%v and %v look different", a.shown(), b.shown())
	}
	if defaultArrangement.shown() != defaultArrangement {
		t.Error("the default changed")
	}
	if a.shown() != layoutPresets[3].l.shown() {
		t.Error("not the preset Monitor on the right")
	}
	// The presets look different from each other.
	for i, p := range layoutPresets {
		for _, q := range layoutPresets[i+1:] {
			if p.l.shown() == q.l.shown() {
				t.Errorf("%q and %q look the same", p.name(), q.name())
			}
		}
	}
}

// Settings files: the slots, read as written; a file from before them
// read from monitorSide and bottomPanelSide into the layout it had;
// impossible slots read as the default; and the sides written beside the
// slots, for an older version.
func TestArrangementSettings(t *testing.T) {
	cases := []struct {
		name string
		json string
		want arrangement
	}{
		{"empty", `{}`, defaultArrangement},
		{"old: monitor right", `{"monitorSide":"right"}`, arrangement{slotRightTop, slotLeftBottom, slotUnderTerminal}},
		{"old: panel right", `{"bottomPanelSide":"right"}`, arrangement{slotLeftTop, slotLeftBottom, slotRightBottom}},
		{"old: both right", `{"monitorSide":"right","bottomPanelSide":"right"}`, arrangement{slotRightTop, slotLeftBottom, slotRightBottom}},
		{"old: unknown side", `{"monitorSide":"top"}`, defaultArrangement},
		{"slots", `{"monitorSlot":"leftBottom","sessionListSlot":"rightTop","bottomPanelSlot":"rightBottom","monitorSide":"right"}`,
			arrangement{slotLeftBottom, slotRightTop, slotRightBottom}},
		{"two in one place", `{"monitorSlot":"leftTop","sessionListSlot":"leftTop","bottomPanelSlot":"underTerminal"}`, defaultArrangement},
		{"panel on the left", `{"monitorSlot":"rightTop","sessionListSlot":"leftBottom","bottomPanelSlot":"leftTop"}`, defaultArrangement},
		{"monitor under the terminal", `{"monitorSlot":"underTerminal","sessionListSlot":"leftBottom","bottomPanelSlot":"rightTop"}`, defaultArrangement},
		{"one slot missing", `{"monitorSlot":"rightTop","sessionListSlot":"leftBottom","monitorSide":"right"}`, defaultArrangement},
		{"unknown place", `{"monitorSlot":"middle","sessionListSlot":"leftBottom","bottomPanelSlot":"underTerminal"}`, defaultArrangement},
	}
	for _, tc := range cases {
		var s config.Settings
		if err := json.Unmarshal([]byte(tc.json), &s); err != nil {
			t.Fatal(err)
		}
		if got := arrangementOf(s); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	for _, l := range reachableArrangements() {
		var s config.Settings
		l.store(&s)
		if got := arrangementOf(s); got != l {
			t.Errorf("%v read back as %v", l, got)
		}
		// What an older version reads: the sides, as near as they say it.
		old := arrangementOf(config.Settings{MonitorSide: s.MonitorSide, BottomPanelSide: s.BottomPanelSide})
		if column(old[blockMonitor]) != column(l[blockMonitor]) || column(old[blockPanel]) != column(l[blockPanel]) {
			t.Errorf("%v: an older version reads %v", l, old)
		}
	}
}

// The app reads an old settings file into the layout it had, and keeps
// the slots once it saves.
func TestLayoutFromOldFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FINALLYSHELL_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"monitorSide":"right","bottomPanelSide":"right","rightPanelWidth":520}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p := newFakePlatform(t)
	a := New(p)
	if want := (arrangement{slotRightTop, slotLeftBottom, slotRightBottom}); a.layout != want || a.rightWidth != 520 {
		t.Fatalf("layout %v, width %v", a.layout, a.rightWidth)
	}
	a.placeBlock(blockSessions, slotLeftTop)
	s := config.LoadSettings()
	if s.MonitorSlot != slotRightTop || s.SessionListSlot != slotLeftTop || s.BottomPanelSlot != slotRightBottom || s.MonitorSide != config.PanelRight || s.BottomPanelSide != config.PanelRight {
		t.Errorf("saved %+v", s)
	}
}

// fitWidths leaves the window's columns their least widths, and the
// terminal its, at the window's least width in every arrangement.
func TestFitWidths(t *testing.T) {
	for _, l := range reachableArrangements() {
		a, _ := testApp(t)
		a.layout = l
		a.sideWidth, a.rightWidth = maxSavedWidth, maxSavedWidth // the widest kept
		m := a.layoutNow(minWindowW, minWindowH)
		used := m.centerMin
		if l.inColumn(-1) {
			used += m.leftW + 1
			if m.leftW < m.leftMin {
				t.Errorf("%v: left %v", l, m.leftW)
			}
		}
		if l.inColumn(1) {
			used += m.rightW + 1
			if m.rightW < m.rightMin {
				t.Errorf("%v: right %v", l, m.rightW)
			}
		}
		if used > minWindowW {
			t.Errorf("%v: %v DIPs needed", l, used)
		}
	}
	// A wide window draws the widths kept.
	if l, r := fitWidths(1280, true, true, 240, 460, 180, 410, 300); l != 240 || r != 460 {
		t.Errorf("wide: %v %v", l, r)
	}
	// The right column gives way first.
	if l, r := fitWidths(900, true, true, 240, 460, 180, 410, 300); l != 240-52 || r != 410 {
		t.Errorf("narrow: %v %v", l, r)
	}
	if got := fitPercent(95, 560, splitLimits{first: 60, second: 120}); got != (559-120)*100/559.0 {
		t.Errorf("percent %v", got)
	}
	if got := fitPercent(50, 560, splitLimits{first: 60, second: 120}); got != 50 {
		t.Errorf("percent %v", got)
	}
}

// The window's least size (main.go).
const minWindowW, minWindowH = 900, 560
