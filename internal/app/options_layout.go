package app

import (
	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// The Layout page of the options shows the main window as a thumbnail,
// whose proportions follow the window as it was last drawn and whose
// blocks are drawn schematically: the server monitor, the session list
// and the bottom panel, which the user drags to another place, and the
// terminal, fixed in the middle. Under it a select per block lists the
// places it may take, for the keyboard and screen readers; presets set
// a whole arrangement in a click, the one matching the window shown as
// pressed; Restore defaults also puts the column widths and dividers
// back. Every change applies to the main window and is saved at once.
//
// While a block is dragged, the thumbnail shows both columns, an empty
// one included, and the place under the terminal: the places the block
// may take are outlined, the one under the pointer filled, and a line
// above says what dropping there does; the terminal and the places it
// may not take are dimmed. Escape gives the drag up, as MyGo's drags do.

// layoutDrag is a block dragged on the Layout page.
type layoutDrag struct{ b block }

// layoutPageState is the Layout page's drag, as the last frame saw it:
// the block dragged, and the place it is over ("" for none).
type layoutPageState struct {
	dragging bool
	drag     block
	over     config.Slot
	// What this frame sees, which the next frame shows.
	seenDragging bool
	seenDrag     block
	seenOver     config.Slot
}

// The thumbnail's largest width and height, in DIPs, which fit the page
// in the options window at its default size, and the main window's size
// it shows before the window was drawn.
const (
	thumbWidth             = 480
	thumbHeight            = 240
	thumbDefaultW          = 1280
	thumbDefaultH          = 820
	thumbBarHeight float32 = 14
)

// layoutMenuItem is the last entry of the context menus of the blocks
// that move: it opens the Layout page.
func (a *App) layoutMenuItem(m *ui.Menu) {
	if m.Item(locales.LayoutMenuItem()).Chosen() {
		a.openLayoutPage()
	}
}

// openLayoutPage opens the options window on the Layout page.
func (a *App) openLayoutPage() {
	a.optionsNav.Page = pageLayout
	a.openOptions()
	a.redraw()
}

// layoutPage is the Layout page.
func (a *App) layoutPage(c *ui.Context) {
	st := &a.layoutUI
	st.seenDragging, st.seenOver = false, ""
	ui.Column(c).Gap(10).Children(func() {
		a.layoutHintLine(c)
		a.layoutThumbnail(c)
		a.layoutSelects(c)
		a.layoutPresetRow(c)
		ui.Row(c).Gap(12).AlignItems(ui.Center).Padding(4, 0, 0, 0).Children(func() {
			widgets.Muted(c, locales.LayoutLocalNote()).FontSize(12).Grow(1).MinWidth(0)
			if ui.Button(c, locales.LayoutRestoreDefaults()).Clicked() {
				a.restoreDefaultLayout()
			}
		})
	})
	if !st.seenDragging {
		st.seenOver = ""
	}
	if st.seenDragging != st.dragging || st.seenDrag != st.drag || st.seenOver != st.over {
		st.dragging, st.drag, st.over = st.seenDragging, st.seenDrag, st.seenOver
		c.Invalidate()
	}
}

// layoutHintLine is the page's hint, or, while a block is dragged, what
// dropping it where the pointer is does.
func (a *App) layoutHintLine(c *ui.Context) {
	st := &a.layoutUI
	ui.Row(c).Height(24).AlignItems(ui.Center).Children(func() {
		if !st.dragging {
			widgets.Muted(c, locales.LayoutHint())
			return
		}
		text := layoutDropText(a.layout, st.drag, st.over)
		ui.Row(c).Padding(3, 8).Radius(4).Background(theme.Accent).Children(func() {
			ui.Text(c, text).TextColor(theme.AccentText).FontSize(12.5).SingleLine()
		}).Role(ui.RoleStatus).Label(text)
	})
}

// layoutDropText says what dropping b on over does in l: over "" is
// over no place b may take.
func layoutDropText(l arrangement, b block, over config.Slot) string {
	switch {
	case over == "" || !allows(b, over):
		return locales.LayoutDragHint()
	case over == l[b]:
		return locales.LayoutDropBack()
	}
	other, to, ok := l.pushed(b, over)
	switch {
	case !ok:
		return locales.LayoutDropTo(slotName(over))
	case to == l[b]:
		return locales.LayoutDropSwap(slotName(over), blockInline(other))
	}
	return locales.LayoutDropPush(slotName(over), blockInline(other), slotName(to))
}

// blockInline is the name of b inside a sentence.
func blockInline(b block) string {
	switch b {
	case blockMonitor:
		return locales.LayoutBlockMonitorInline()
	case blockSessions:
		return locales.LayoutBlockSessionsInline()
	}
	return locales.LayoutBlockPanelInline()
}

// thumbGeometry is the thumbnail's sizes for l: the body's size under
// its bar, the columns' widths (0 for none) and the dividers' shares.
type thumbGeometry struct {
	w, h                     float32
	left, right              float32
	leftPct, rightPct, under float32
}

// thumbGeometryFor works out the thumbnail of l, with both columns and
// the place under the terminal while a block is dragged.
func (a *App) thumbGeometryFor(l arrangement, dragging bool) thumbGeometry {
	ww, wh := a.mainW, a.mainH
	if ww <= 0 || wh <= 0 {
		ww, wh = thumbDefaultW, thumbDefaultH
	}
	hasLeft, hasRight := l.inColumn(-1) || dragging, l.inColumn(1) || dragging
	rightMin, centerMin := float32(columnMinWidth), float32(terminalMinWidth)
	if column(l[blockPanel]) == 1 {
		rightMin = panelColumnMinWidth
	}
	if l[blockPanel] == slotUnderTerminal {
		centerMin = centerMinWidth
	}
	left, right := fitWidths(ww, hasLeft, hasRight, a.sideWidth, max(a.rightWidth, rightMin), columnMinWidth, rightMin, centerMin)
	k := min(thumbWidth/ww, thumbHeight/wh)
	g := thumbGeometry{w: ww * k, h: wh * k}
	if hasLeft {
		g.left = max(left*k, thumbColumnMin)
	}
	if hasRight {
		g.right = max(right*k, thumbColumnMin)
	}
	top := func(s config.Slot) block { b, _ := l.at(s); return b }
	g.leftPct = fitPercent(a.monitorPct, wh, splitLimits{first: blockMinHeight(top(slotLeftTop)), second: blockMinHeight(top(slotLeftBottom))})
	g.rightPct = fitPercent(a.rightMonitorPct, wh, splitLimits{first: blockMinHeight(top(slotRightTop)), second: blockMinHeight(top(slotRightBottom))})
	g.under = fitPercent(a.terminalPct, wh, terminalLimits)
	return g
}

// layoutThumbnail is the thumbnail of the main window: a bar on top, as
// a window's title bar, then the columns and the terminal. The places
// keep their keys whatever the frame shows, so that a block dragged
// stays the source of its drag as the empty places appear.
func (a *App) layoutThumbnail(c *ui.Context) {
	st := &a.layoutUI
	l := a.layout
	g := a.thumbGeometryFor(l, st.dragging)
	ui.Column(c).Width(g.w).Shrink(0).Border(1, theme.Border).Radius(6).Clip().Background(theme.Background).
		Role(ui.RoleGroup).Label(locales.OptionsLayout()).Children(func() {
		ui.Row(c).Height(thumbBarHeight).Gap(3).PaddingX(6).AlignItems(ui.Center).Background(colors.sidebar).
			BorderWidth(0, 0, 1, 0).BorderColor(theme.Border).Children(func() {
			for range 3 {
				ui.Box(c).Size(5, 5).Radius(2.5).Background(theme.TextMuted.Alpha(0.5))
			}
		})
		ui.Row(c).Height(g.h).AlignItems(ui.Stretch).Children(func() {
			if g.left > 0 {
				ui.Column(c.Key("left")).Width(g.left).Shrink(0).Background(colors.sidebar).
					BorderWidth(0, 1, 0, 0).BorderColor(theme.Border).Children(func() {
					a.thumbColumn(c, l, slotLeftTop, slotLeftBottom, g.leftPct, g.h)
				})
			}
			ui.Column(c.Key("center")).Grow(1).MinWidth(0).Children(func() {
				under := l[blockPanel] == slotUnderTerminal || st.dragging
				term := ui.Box(c.Key("terminal"))
				if under {
					term.Height(g.h * g.under / 100).Shrink(0)
				} else {
					term.Grow(1)
				}
				term.Children(func() { a.thumbTerminal(c) })
				if under {
					a.thumbCell(c, l, slotUnderTerminal, func(e ui.Element) { e.Grow(1).BorderWidth(1, 0, 0, 0).BorderColor(theme.Border) })
				}
			})
			if g.right > 0 {
				ui.Column(c.Key("right")).Width(g.right).Shrink(0).Background(colors.sidebar).
					BorderWidth(0, 0, 0, 1).BorderColor(theme.Border).Children(func() {
					a.thumbColumn(c, l, slotRightTop, slotRightBottom, g.rightPct, g.h)
				})
			}
		})
	})
}

// thumbColumn is a column of the thumbnail: the blocks of its places,
// top over bottom at pct of h, or the one there is filling it; both
// places while a block is dragged.
func (a *App) thumbColumn(c *ui.Context, l arrangement, top, bottom config.Slot, pct, h float32) {
	_, hasTop := l.at(top)
	_, hasBottom := l.at(bottom)
	both := (hasTop && hasBottom) || a.layoutUI.dragging
	if both || hasTop {
		a.thumbCell(c, l, top, func(e ui.Element) {
			if both {
				e.Height(h*pct/100).Shrink(0).BorderWidth(0, 0, 1, 0).BorderColor(theme.Border)
			} else {
				e.Grow(1)
			}
		})
	}
	if both || hasBottom {
		a.thumbCell(c, l, bottom, func(e ui.Element) { e.Grow(1) })
	}
}

// thumbCell is the place s of the thumbnail, sized by size: its block,
// and while a block is dragged, the outline showing whether that block
// may go there, which takes it.
func (a *App) thumbCell(c *ui.Context, l arrangement, s config.Slot, size func(e ui.Element)) {
	st := &a.layoutUI
	cell := ui.Column(c.Key(string(s))).MinHeight(0).Clip()
	size(cell)
	cell.Children(func() {
		if b, ok := l.at(s); ok {
			a.thumbBlock(c, b)
		}
		if !st.dragging {
			return
		}
		d := st.drag
		// The place the block left covers it fully: its copy follows
		// the pointer.
		inset := float32(2)
		if l[d] == s {
			inset = 0
		}
		over := ui.Column(c).Absolute().Top(inset).Left(inset).Right(inset).Bottom(inset).Radius(4).Center().
			Role(ui.RoleGroup).Label(slotName(s))
		if !allows(d, s) {
			over.Background(dimColor())
			return
		}
		if v, ok := ui.Drop[layoutDrag](over); ok {
			a.placeBlock(v.b, s)
		}
		if v, ok := ui.DragOver[layoutDrag](over); ok && v.b == d {
			st.seenOver = s
		}
		hovered := st.over == s
		over.Border(2, theme.Accent).BorderStyle(ui.BorderDashed)
		_, taken := l.at(s)
		label := ""
		switch {
		case l[d] == s:
			over.Background(theme.Background)
			label = locales.LayoutOriginalPlace()
		case !taken:
			label = slotName(s)
		}
		if hovered {
			over.BorderStyle(ui.BorderSolid).Background(theme.Accent.Alpha(0.22))
		}
		over.Children(func() {
			if label != "" {
				ui.Text(c, label).TextColor(theme.Accent).FontSize(12).SingleLine()
			}
		})
	})
}

// dimColor is what covers a place a dragged block may not take, and the
// terminal.
func dimColor() ui.Color { return ui.RGB(120, 120, 120).Alpha(0.45) }

// The thumbnail's columns are at least thumbColumnMin wide, whatever the
// window's proportions, so that a block's short name, after its padding
// and grip, fits with room to spare for a wider font.
const (
	thumbColumnMin float32 = 84
	thumbPadX      float32 = 4
	thumbGripSize  float32 = 10
	thumbGripGap   float32 = 2
	thumbNameSize  float32 = 11.5
)

// blockShortName is the name of b in the thumbnail, where a column is
// narrow: the full name is its tooltip and accessible name.
func blockShortName(b block) string {
	switch b {
	case blockMonitor:
		return locales.LayoutBlockMonitorShort()
	case blockSessions:
		return locales.LayoutBlockSessionsShort()
	}
	return locales.LayoutBlockPanelShort()
}

// thumbBlock is b drawn schematically, the source of its drag: a grip
// and its name, and lines that suggest what it shows.
func (a *App) thumbBlock(c *ui.Context, b block) {
	st := &a.layoutUI
	bg := colors.sidebar
	if b == blockPanel {
		bg = theme.Background
	}
	el := ui.Column(c).Fill().MinHeight(0).Padding(5, thumbPadX).Gap(4).Background(bg).Clip().
		Cursor(ui.CursorGrab).Drag(layoutDrag{b}).Role(ui.RoleGroup).Label(blockName(b)).Tooltip(blockName(b))
	if el.Dragging() {
		st.seenDragging, st.seenDrag = true, b
		// Its copy follows the pointer lifted, as the place it left
		// shows under the outline on top of it.
		el.Rotate(-2).Shadow(0, 4, 14, 0, ui.RGB(0, 0, 0).Alpha(0.25)).Border(1, theme.Accent)
	}
	el.Children(func() {
		ui.Row(c).Gap(thumbGripGap).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Get("grip-vertical")).FontSize(thumbGripSize).Width(thumbGripSize).Shrink(0).TextColor(theme.TextMuted)
			ui.Text(c, blockShortName(b)).FontSize(thumbNameSize).SingleLine()
		})
		bar := func(w float32, color ui.Color, h float32) {
			ui.Row(c).FillWidth().Height(h).Radius(h / 2).Background(theme.TextMuted.Alpha(0.15)).Children(func() {
				ui.Box(c).Width(w).Height(h).Radius(h / 2).Background(color)
			})
		}
		switch b {
		case blockMonitor:
			bar(14, colors.cpu, 4)
			bar(46, colors.mem, 4)
			bar(6, colors.swap, 4)
			ui.Box(c).FillWidth().Height(16).Radius(2).Background(colors.cpu.Alpha(0.35))
		case blockSessions:
			ui.Box(c).FillWidth().Height(8).Radius(2).Background(theme.Accent)
			for range 3 {
				ui.Box(c).FillWidth().Height(6).Radius(2).Background(theme.TextMuted.Alpha(0.15))
			}
		case blockPanel:
			ui.Row(c).Gap(6).Clip().Children(func() {
				for i, name := range panelTabNames {
					t := ui.Text(c, name()).FontSize(10).SingleLine().Shrink(0).TextColor(theme.TextMuted)
					if i == 0 {
						t.TextColor(theme.Accent)
					}
				}
			})
			for range 2 {
				ui.Box(c).FillWidth().Height(5).Radius(2).Background(theme.TextMuted.Alpha(0.15))
			}
		}
	})
}

// thumbTerminal is the terminal in the thumbnail: dark, with a lock and
// "Fixed", taking no drag; dimmed while a block is dragged.
func (a *App) thumbTerminal(c *ui.Context) {
	ui.Column(c).Fill().Padding(5, 6).Gap(3).Background(ui.RGB(36, 36, 36)).Clip().
		Role(ui.RoleGroup).Label(locales.LayoutTerminal() + ", " + locales.LayoutFixed()).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.LayoutTerminal()).FontSize(12).TextColor(ui.RGB(230, 230, 230)).SingleLine()
			ui.Row(c).Gap(2).Padding(1, 4).Radius(3).Border(1, ui.RGB(110, 110, 110)).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Get("lock")).FontSize(10).TextColor(ui.RGB(170, 170, 170))
				ui.Text(c, locales.LayoutFixed()).FontSize(10).TextColor(ui.RGB(170, 170, 170)).SingleLine()
			})
		})
		for i, w := range []float32{0.55, 0.4, 0.3} {
			color := ui.RGB(150, 150, 150).Alpha(0.5)
			if i == 0 {
				color = ui.RGB(110, 190, 120).Alpha(0.7)
			}
			ui.Box(c).Width(0).Height(5).Radius(2).Background(color).FillWidth().MaxWidth(w * 300)
		}
		if a.layoutUI.dragging {
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(dimColor())
		}
	})
}

// layoutLabelWidth is the width of the labels before the first select
// of a row, which lines the selects up.
const layoutLabelWidth = 96

// layoutPresetSize is the presets' font size.
const layoutPresetSize float32 = 12.5

// layoutSelects are the selects of the blocks' places, each listing the
// places its block may take; choosing a taken one moves the block there
// as a drop does.
func (a *App) layoutSelects(c *ui.Context) {
	sel := func(b block, first bool) {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			label := ui.Text(c, blockName(b)).SingleLine()
			if first {
				label.Width(layoutLabelWidth)
			}
			slots := blockSlots[b]
			names := make([]string, len(slots))
			chosen := ""
			for i, s := range slots {
				names[i] = slotName(s)
				if s == a.layout[b] {
					chosen = names[i]
				}
			}
			if ui.Select(c, &chosen, names).Width(170).Label(locales.LayoutPositionOf(blockName(b))).Changed() {
				for i, n := range names {
					if n == chosen {
						a.placeBlock(b, slots[i])
					}
				}
			}
		})
	}
	ui.Row(c).Gap(20).Wrap().Children(func() {
		sel(blockMonitor, true)
		sel(blockSessions, false)
	})
	sel(blockPanel, true)
}

// layoutPresetRow is the presets, the one the window matches pressed.
func (a *App) layoutPresetRow(c *ui.Context) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		// A little smaller than the selects, so that the four fit beside
		// their label in the window at its default width.
		ui.Text(c, locales.LayoutPresets()).SingleLine().Margin(0, 4, 0, 0)
		for _, p := range layoutPresets {
			on := a.layout.shown() == p.l.shown()
			b := ui.Toggle(c, &on, "").Padding(5, 9).Label(p.name())
			if on {
				b.Border(1, theme.Accent).Background(theme.Accent.Alpha(0.08))
			}
			b.Children(func() {
				t := ui.Text(c, p.name()).FontSize(layoutPresetSize).SingleLine()
				if on {
					t.TextColor(theme.Accent)
				}
			})
			if b.Changed() {
				a.setLayout(p.l)
			}
		}
	})
}
