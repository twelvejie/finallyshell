package app

import (
	"finallyshell/internal/config"

	"github.com/egoist/mygo/ui"
)

// The main window is built from the arrangement of its blocks
// (layout.go): a column on the terminal's left with the blocks of its
// two places, the terminal with the place under it, and a column on the
// terminal's right, full height, with the blocks of its two places. A
// block alone in its column fills it; a column with no block goes away
// and the terminal takes its width.
//
// Sizes belong to the columns and their dividers, not to the blocks, so
// that a block moving keeps the dividers where they were: the left
// column's width (sideWidth) and its top place's share of its height
// (monitorPct, named after the monitor that is there by default), the
// right column's width (rightWidth, kept from the window's right edge)
// and its top place's share (rightMonitorPct), and the terminal's share
// above the place under it (terminalPct).
//
// Each block keeps its least size in every place, and the terminal its
// least width, as the dividers are dragged (the limits below) and as
// the window narrows: then the columns are drawn narrower than the
// sizes kept, down to their least widths, the right one first, and get
// their sizes back as it widens (fitWidths). At the window's least size,
// 900 by 560 DIPs, every arrangement fits: the widest is a column on
// each side with the panel on the right, 180 + 410 + 300 DIPs and two
// dividers, and the tallest column needs 120 + 90.

// The least sizes of the blocks and the terminal, in DIPs.
const (
	// columnMinWidth is a column's least width without the panel in it:
	// the monitor's tables stay readable, the session list its names.
	columnMinWidth = 180
	// panelColumnMinWidth is the right column's least width with the
	// panel in it: the panes inside the panel keep their own least
	// sizes, the widest being the Processes details' fields beside the
	// environment (procFieldsLimits, 200 DIPs each, and the divider).
	panelColumnMinWidth = 410
	// centerMinWidth is the terminal's least width over the panel: the
	// file table keeps its columns. terminalMinWidth is the terminal's
	// alone: a few words of a line.
	centerMinWidth   = 420
	terminalMinWidth = 300
	// terminalMinHeight is the terminal's least height above the panel:
	// a few rows above its command bar.
	terminalMinHeight = 140
)

// blockMinHeight is the least height of b in a column, or of the panel
// under the terminal: the monitor keeps its IP line, the session list
// its title and a row, the panel its tabs, path bar and a row of the
// table.
func blockMinHeight(b block) float32 {
	switch b {
	case blockMonitor:
		return 60
	case blockSessions:
		return 90
	}
	return 120
}

// blockMinWidth is the least width of the column holding b.
func blockMinWidth(b block) float32 {
	if b == blockPanel {
		return panelColumnMinWidth
	}
	return columnMinWidth
}

// mainLayout is what the main window shows of its blocks, worked out
// from the arrangement and the panel's state, for a frame.
type mainLayout struct {
	// The blocks in each column's places, and whether there is one.
	leftTop, leftBottom, rightTop, rightBottom     block
	hasLT, hasLB, hasRT, hasRB                     bool
	panelUnder                                     bool // the panel shows under the terminal
	panelHidden                                    bool // collapsed, under the terminal or on the right
	panelGone                                      bool // maximized, or in a window of its own
	hiddenStrip                                    bool // the panel hidden alone on the right: the strip
	panelMax                                       bool // the panel in place of the terminal
	leftMin, rightMin, centerMin                   float32
	leftW, rightW                                  float32 // as drawn this frame
	leftPct, rightPct, termPct                     float32 // as drawn this frame
	leftLimits, rightLimits, splitLeft, splitRight splitLimits
}

// layoutNow works out the frame's layout in a window w by h DIPs: 0 by 0
// for the sizes kept, unfitted.
func (a *App) layoutNow(w, h float32) mainLayout {
	l := a.layout
	var m mainLayout
	m.panelMax = a.panelMaximized()
	m.panelGone = m.panelMax || a.panelRowOf(a.current()) != nil
	m.panelHidden = a.bottomHidden && !m.panelGone
	take := func(s config.Slot) (block, bool) {
		b, ok := l.at(s)
		if ok && b == blockPanel && m.panelGone {
			return 0, false
		}
		return b, ok
	}
	m.leftTop, m.hasLT = take(slotLeftTop)
	m.leftBottom, m.hasLB = take(slotLeftBottom)
	m.rightTop, m.hasRT = take(slotRightTop)
	m.rightBottom, m.hasRB = take(slotRightBottom)
	m.panelUnder = l[blockPanel] == slotUnderTerminal && !m.panelGone
	// Hidden alone on the right, the panel takes its column away.
	if m.panelHidden && column(l[blockPanel]) == 1 {
		alone := (m.hasRT && m.rightTop == blockPanel && !m.hasRB) || (m.hasRB && m.rightBottom == blockPanel && !m.hasRT)
		if alone {
			m.hiddenStrip = true
			m.hasRT, m.hasRB = false, false
		}
	}

	m.leftMin, m.rightMin = columnMinWidth, columnMinWidth
	for _, p := range []struct {
		b  block
		ok bool
	}{{m.rightTop, m.hasRT}, {m.rightBottom, m.hasRB}} {
		if p.ok && !(p.b == blockPanel && m.panelHidden) {
			m.rightMin = max(m.rightMin, blockMinWidth(p.b))
		}
	}
	m.centerMin = terminalMinWidth
	if m.panelUnder {
		m.centerMin = centerMinWidth
	}
	hasLeft, hasRight := m.hasLT || m.hasLB, m.hasRT || m.hasRB
	// The column is drawn at least as wide as what is in it needs now,
	// however it got narrower while the panel was away (mainWindow
	// keeps that width too).
	m.leftW, m.rightW = a.sideWidth, a.rightWidth
	if hasRight {
		m.rightW = max(m.rightW, m.rightMin)
	}
	if w > 0 {
		m.leftW, m.rightW = fitWidths(w, hasLeft, hasRight, m.leftW, m.rightW, m.leftMin, m.rightMin, m.centerMin)
	}
	// The left divider leaves the terminal its width, and the right
	// column the width it has.
	m.splitLeft = splitLimits{first: m.leftMin, second: m.centerMin}
	if hasRight {
		m.splitLeft.second += m.rightW + 1
	}
	m.splitRight = splitLimits{first: m.rightMin, second: m.centerMin}

	m.leftLimits = splitLimits{first: blockMinHeight(m.leftTop), second: blockMinHeight(m.leftBottom), vertical: true, percent: true}
	m.rightLimits = splitLimits{first: blockMinHeight(m.rightTop), second: blockMinHeight(m.rightBottom), vertical: true, percent: true}
	m.leftPct, m.rightPct, m.termPct = a.monitorPct, a.rightMonitorPct, a.terminalPct
	if h > 0 {
		m.leftPct = fitPercent(m.leftPct, h, m.leftLimits)
		m.rightPct = fitPercent(m.rightPct, h, m.rightLimits)
		m.termPct = fitPercent(m.termPct, h, terminalLimits)
	}
	return m
}

// fitWidths are the widths the columns are drawn at in a window w DIPs
// wide: the widths kept, left and right, less what the terminal needs
// to keep its least width, taken from the right column first, then the
// left, neither going below its least width.
func fitWidths(w float32, hasLeft, hasRight bool, left, right, leftMin, rightMin, centerMin float32) (float32, float32) {
	need := centerMin
	if hasLeft {
		need += left + 1 // and the divider
	}
	if hasRight {
		need += right + 1
	}
	over := need - w
	if over > 0 && hasRight && right > rightMin {
		cut := min(over, right-rightMin)
		right -= cut
		over -= cut
	}
	if over > 0 && hasLeft && left > leftMin {
		left -= min(over, left-leftMin)
	}
	return left, right
}

// fitPercent is the share pct kept for a vertical divider as drawn in a
// window h DIPs high: within what leaves both panes their least heights,
// when there is room for both.
func fitPercent(pct, h float32, l splitLimits) float32 {
	room := h - 1
	if room <= l.first+l.second {
		return pct
	}
	lo, hi := l.first*100/room, (room-l.second)*100/room
	return min(max(pct, lo), hi)
}

// mainWindow builds the main window's blocks and the terminal, as the
// arrangement places them.
func (a *App) mainWindow(c *ui.Context) {
	a.mainW, a.mainH = c.Size()
	a.widenRightColumn(c)
	m := a.layoutNow(a.mainW, a.mainH)
	withRight := func() { a.centerAndRight(c, &m) }
	if !m.hasLT && !m.hasLB {
		withRight()
		return
	}
	left := func() {
		ui.Column(c).Fill().Background(colors.sidebar).Children(func() {
			a.columnBlocks(c, m.leftTop, m.leftBottom, m.hasLT, m.hasLB, &a.monitorPct, m.leftPct, defaultMonitorPct, m.leftLimits, false)
		})
	}
	w := m.leftW
	split := ui.Split(c, &w, left, withRight).SplitReset(defaultSideWidth).Fill()
	a.splitMoved(c, split, &w, m.splitLeft)
	if w != m.leftW {
		a.sideWidth = w
	}
}

// centerAndRight is the terminal with the place under it, and the right
// column beside it when it has a block.
func (a *App) centerAndRight(c *ui.Context, m *mainLayout) {
	center := func() { a.centerArea(c, m) }
	if !m.hasRT && !m.hasRB {
		center()
		return
	}
	right := func() {
		ui.Column(c).Fill().Background(theme.Background).Children(func() {
			a.columnBlocks(c, m.rightTop, m.rightBottom, m.hasRT, m.hasRB, &a.rightMonitorPct, m.rightPct, defaultRightMonitorPct, m.rightLimits, true)
		})
	}
	w := m.rightW
	a.endSplit(c, &w, defaultRightWidth, m.splitRight, center, right).Fill()
	if w != m.rightW {
		a.rightWidth = w
	}
}

// centerArea is the terminal over the panel, or over its tabs alone
// while it is collapsed (panelhide.go); the terminal alone while the
// panel is elsewhere, with the strip that shows the panel hidden on the
// right (rightcolumn.go); the panel alone while it is maximized
// (paneltab.go).
func (a *App) centerArea(c *ui.Context, m *mainLayout) {
	switch {
	case m.panelMax:
		a.bottomPanel(c, &a.bottomTab)
	case m.hiddenStrip:
		a.hiddenRightMainArea(c)
	case m.panelUnder && m.panelHidden:
		a.collapsedMainArea(c)
	case m.panelUnder:
		pct := m.termPct
		split := ui.SplitVerticalPercent(c, &pct, func() { a.terminalArea(c) }, func() { a.bottomPanel(c, &a.bottomTab) }).SplitReset(defaultTerminalPct).Fill()
		a.splitMoved(c, split, &pct, terminalLimits)
		if pct != m.termPct {
			a.terminalPct = pct
		}
	default:
		a.terminalArea(c)
	}
}

// columnBlocks fills a column with the blocks of its places, top over
// bottom divided at *pct (drawn at shown), or the one there is.
func (a *App) columnBlocks(c *ui.Context, top, bottom block, hasTop, hasBottom bool, pct *float32, shown, reset float32, l splitLimits, right bool) {
	build := func(b block) func() { return func() { a.blockView(c, b, right) } }
	switch {
	case hasTop && hasBottom:
		// The hidden panel is its row of tabs, and the other block
		// takes the height.
		if a.bottomHidden && (top == blockPanel || bottom == blockPanel) {
			other, onTop := bottom, top == blockPanel
			if !onTop {
				other = top
			}
			ui.Column(c).Fill().Children(func() {
				if onTop {
					a.panelTabRowAt(c, a.bottomTabs(), &a.bottomTab, true, true)
				}
				ui.Column(c).Grow(1).MinHeight(0).FillWidth().Children(build(other))
				if !onTop {
					a.panelTabRowAt(c, a.bottomTabs(), &a.bottomTab, true, false)
				}
			})
			return
		}
		p := shown
		split := ui.SplitVerticalPercent(c, &p, build(top), build(bottom)).SplitReset(reset).Fill()
		a.splitMoved(c, split, &p, l)
		if p != shown {
			*pct = p
		}
	case hasTop:
		build(top)()
	case hasBottom:
		build(bottom)()
	}
}

// blockView is the block b in a column; on the right, on the left
// column's color, as it is there.
func (a *App) blockView(c *ui.Context, b block, right bool) {
	switch b {
	case blockMonitor:
		if right {
			a.rightMonitor(c)
			return
		}
		a.monitorPanel(c)
	case blockSessions:
		if right {
			ui.Column(c).Fill().Background(colors.sidebar).Children(func() { a.sessionPanel(c) })
			return
		}
		a.sessionPanel(c)
	case blockPanel:
		a.bottomPanel(c, &a.bottomTab)
	}
}

// setLayout moves the blocks to l, saved at once, keeping the sizes.
func (a *App) setLayout(l arrangement) {
	if !l.valid() || l == a.layout {
		return
	}
	a.layout = l
	a.saveLayout()
	a.redraw()
}

// widenRightColumn keeps the right column's width at least what the
// blocks it shows need: the panel's least width once the panel is back
// in it, however it comes back (shown again, restored from maximized,
// its window closed, moved there) and however the column got narrower
// while it was away (dragged with the panel hidden, maximized, in its
// own window or elsewhere, or a settings file). The one rule for every
// way; the width is saved once the frame rests, as a drag's.
func (a *App) widenRightColumn(c *ui.Context) {
	m := a.layoutNow(0, 0)
	if (m.hasRT || m.hasRB) && a.rightWidth < m.rightMin {
		a.rightWidth = m.rightMin
		a.layoutDirty, a.layoutAt = true, c.Now()
		c.After(layoutSaveDelay)
	}
}

// placeBlock moves b to s, as dragging it there on the Layout page does.
func (a *App) placeBlock(b block, s config.Slot) { a.setLayout(a.layout.place(b, s)) }

// restoreDefaultLayout puts the blocks back in their default places and
// every column width and divider back at its default, as the Layout
// page's Restore defaults does.
func (a *App) restoreDefaultLayout() {
	a.layout = defaultArrangement
	a.sideWidth, a.monitorPct, a.terminalPct = defaultSideWidth, defaultMonitorPct, defaultTerminalPct
	a.rightWidth, a.rightMonitorPct = defaultRightWidth, defaultRightMonitorPct
	a.saveLayout()
	a.redraw()
}

// panelAloneOnRight reports whether the panel is in the right column
// with no block in its other place.
func (a *App) panelAloneOnRight() bool {
	l := a.layout
	switch l[blockPanel] {
	case slotRightTop:
		_, ok := l.at(slotRightBottom)
		return !ok
	case slotRightBottom:
		_, ok := l.at(slotRightTop)
		return !ok
	}
	return false
}
