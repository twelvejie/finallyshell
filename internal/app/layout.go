package app

import (
	"slices"

	"finallyshell/internal/config"
	"finallyshell/locales"
)

// The main window's layout is three movable blocks in fixed places
// around the terminal, which never moves: the server monitor, the
// session list and the bottom panel (see layoutview.go for how the window
// is built from it, and options_layout.go for the Layout page that
// changes it). The places are the top and bottom of the column on the
// terminal's left, the same on its right, and the place under the
// terminal. The monitor and the session list take any place in a
// column; the panel takes the place under the terminal or one in the
// right column.
//
// This file is the model alone: which block may go where, moving one
// (swapping with the block in the way), the presets, and reading the
// arrangement from the settings, older files' keys included. It knows
// nothing of sizes: those belong to the columns and their dividers.

// block is a movable block of the main window.
type block int

const (
	blockMonitor block = iota
	blockSessions
	blockPanel
	blockCount
)

// The places, by their names in the settings.
const (
	slotLeftTop       = config.SlotLeftTop
	slotLeftBottom    = config.SlotLeftBottom
	slotRightTop      = config.SlotRightTop
	slotRightBottom   = config.SlotRightBottom
	slotUnderTerminal = config.SlotUnderTerminal
)

// allSlots are the places, in the order the Layout page lists them.
var allSlots = []config.Slot{slotLeftTop, slotLeftBottom, slotRightTop, slotRightBottom, slotUnderTerminal}

// blockSlots are the places each block may take, in the order a block
// pushed out of its place looks for a free one: the panel goes back
// under the terminal first.
var blockSlots = [blockCount][]config.Slot{
	blockMonitor:  {slotLeftTop, slotLeftBottom, slotRightTop, slotRightBottom},
	blockSessions: {slotLeftTop, slotLeftBottom, slotRightTop, slotRightBottom},
	blockPanel:    {slotUnderTerminal, slotRightTop, slotRightBottom},
}

// allows reports whether b may take the place s.
func allows(b block, s config.Slot) bool { return slices.Contains(blockSlots[b], s) }

// arrangement is the place of each block, by block.
type arrangement [blockCount]config.Slot

// defaultArrangement is FinalShell's: the monitor over the session list
// on the left, the panel under the terminal.
var defaultArrangement = arrangement{
	blockMonitor:  slotLeftTop,
	blockSessions: slotLeftBottom,
	blockPanel:    slotUnderTerminal,
}

// valid reports whether every block is in a place it may take, each in
// a place of its own.
func (l arrangement) valid() bool {
	for b, s := range l {
		if !allows(block(b), s) {
			return false
		}
		for o := block(b) + 1; o < blockCount; o++ {
			if l[o] == s {
				return false
			}
		}
	}
	return true
}

// at is the block in the place s, with ok false when it is free.
func (l arrangement) at(s config.Slot) (b block, ok bool) {
	for b, t := range l {
		if t == s {
			return block(b), true
		}
	}
	return 0, false
}

// place moves b to s. The block in s, if any, takes b's old place, or,
// when it may not, its first free place (the panel goes back under the
// terminal). A place b may not take changes nothing.
func (l arrangement) place(b block, s config.Slot) arrangement {
	other, to, ok := l.pushed(b, s)
	if !allows(b, s) {
		return l
	}
	l[b] = s
	if ok {
		l[other] = to
	}
	return l
}

// pushed is what moving b to s does to the block already there: that
// block and the place it goes to; ok is false when s is free, is b's
// own, or b may not take it.
func (l arrangement) pushed(b block, s config.Slot) (other block, to config.Slot, ok bool) {
	from := l[b]
	other, taken := l.at(s)
	if !allows(b, s) || !taken || other == b {
		return 0, "", false
	}
	if allows(other, from) {
		return other, from, true
	}
	moved := l
	moved[b] = s
	for _, t := range blockSlots[other] {
		if _, busy := moved.at(t); !busy {
			return other, t, true
		}
	}
	// Not reached: five places hold three blocks, and every block may
	// take three or more.
	return 0, "", false
}

// column is which side a place is on: -1 left, 1 right, 0 under the
// terminal.
func column(s config.Slot) int {
	switch s {
	case slotLeftTop, slotLeftBottom:
		return -1
	case slotRightTop, slotRightBottom:
		return 1
	}
	return 0
}

// inColumn reports whether a block is in the column on side (-1 left,
// 1 right).
func (l arrangement) inColumn(side int) bool {
	return slices.ContainsFunc(l[:], func(s config.Slot) bool { return column(s) == side })
}

// shown is l as the window shows it: a block alone in its column fills
// it, top or bottom alike, so it is taken to the top. Two arrangements
// with the same shown look the same.
func (l arrangement) shown() arrangement {
	for _, side := range []struct{ top, bottom config.Slot }{{slotLeftTop, slotLeftBottom}, {slotRightTop, slotRightBottom}} {
		_, top := l.at(side.top)
		if b, bottom := l.at(side.bottom); bottom && !top {
			l[b] = side.top
		}
	}
	return l
}

// arrangementOf reads the arrangement from the settings: their slots, or,
// in a file written before them, the sides of the monitor and the panel;
// a combination that is not possible is the default.
func arrangementOf(s config.Settings) arrangement {
	l := arrangement{blockMonitor: s.MonitorSlot, blockSessions: s.SessionListSlot, blockPanel: s.BottomPanelSlot}
	if l == (arrangement{}) {
		l = defaultArrangement
		if s.MonitorSide == config.PanelRight {
			l[blockMonitor] = slotRightTop
		}
		if s.BottomPanelSide == config.PanelRight {
			l[blockPanel] = slotRightBottom
		}
	}
	if !l.valid() {
		return defaultArrangement
	}
	return l
}

// store writes l into the settings: the slots, and the sides an older
// version of the app reads, as near as they say it (the session list
// stays on the left there).
func (l arrangement) store(s *config.Settings) {
	s.MonitorSlot, s.SessionListSlot, s.BottomPanelSlot = l[blockMonitor], l[blockSessions], l[blockPanel]
	s.MonitorSide, s.BottomPanelSide = "", ""
	if column(l[blockMonitor]) == 1 {
		s.MonitorSide = config.PanelRight
	}
	if column(l[blockPanel]) == 1 {
		s.BottomPanelSide = config.PanelRight
	}
}

// layoutPreset is an arrangement the Layout page sets in one click.
type layoutPreset struct {
	name func() string
	l    arrangement
}

// layoutPresets are the Layout page's presets, in its order. Those the
// context menus reach (the monitor or the panel moved to the right) are
// what the menus make of the default layout.
var layoutPresets = []layoutPreset{
	{locales.LayoutPresetDefault, defaultArrangement},
	{locales.LayoutPresetSessionsTop, arrangement{blockMonitor: slotLeftBottom, blockSessions: slotLeftTop, blockPanel: slotUnderTerminal}},
	{locales.LayoutPresetPanelRight, arrangement{blockMonitor: slotLeftTop, blockSessions: slotLeftBottom, blockPanel: slotRightBottom}},
	{locales.LayoutPresetMonitorRight, arrangement{blockMonitor: slotRightTop, blockSessions: slotLeftBottom, blockPanel: slotUnderTerminal}},
}

// reachableArrangements are every possible arrangement, in a fixed
// order.
func reachableArrangements() []arrangement {
	var out []arrangement
	for _, m := range blockSlots[blockMonitor] {
		for _, s := range blockSlots[blockSessions] {
			for _, p := range blockSlots[blockPanel] {
				if l := (arrangement{m, s, p}); l.valid() {
					out = append(out, l)
				}
			}
		}
	}
	return out
}

// blockName is the name of b, as the Layout page and its select show it.
func blockName(b block) string {
	switch b {
	case blockMonitor:
		return locales.LayoutBlockMonitor()
	case blockSessions:
		return locales.LayoutBlockSessions()
	}
	return locales.LayoutBlockPanel()
}

// slotName is the name of the place s.
func slotName(s config.Slot) string {
	switch s {
	case slotLeftTop:
		return locales.LayoutSlotLeftTop()
	case slotLeftBottom:
		return locales.LayoutSlotLeftBottom()
	case slotRightTop:
		return locales.LayoutSlotRightTop()
	case slotRightBottom:
		return locales.LayoutSlotRightBottom()
	}
	return locales.LayoutSlotUnderTerminal()
}
