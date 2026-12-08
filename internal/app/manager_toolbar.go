package app

import (
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// The connection manager's toolbar keeps its buttons out of its overflow
// menu as long as the window can: the folder filter and the search field
// give way first, down to their least widths, from the room the buttons
// take, measured in the fonts the system has (ui.ShapeText) with a
// margin for what the measure misses.

// The folder filter's and the search field's widths, most and least.
const (
	managerFilterMax, managerFilterMin = 150, 80
	managerSearchMax, managerSearchMin = 220, 90
)

// managerToolbarMargin is how much more room the buttons get than
// measured: 15%.
const managerToolbarMargin = 1.15

// themeTextWidth is how wide s is in the theme's font.
func themeTextWidth(s string) float32 {
	w, _ := ui.ShapeText(s, ui.Font{Family: theme.Font, Size: theme.FontSize}, 0).Size()
	return w
}

// managerToolbarNeed is the room the toolbar's buttons take, with the
// margin: four with an icon and text, two with an icon alone.
func managerToolbarNeed() float32 {
	pad, gap, icon := 2*theme.Space(2.5), theme.Space(1.5), float32(15)
	var w float32
	for _, s := range []string{locales.NewConnection(), locales.NewFolder(), locales.Import(), locales.KeyManagerShort()} {
		w += pad + icon + gap + themeTextWidth(s)
	}
	w += 2 * (pad + icon)
	w += 5 * theme.Space(1) // between the buttons
	return w * managerToolbarMargin
}

// managerSideWidths are the widths of the folder filter and the search
// field in a toolbar row rowW wide, the previous frame's: what is left
// beside the buttons and "Show deleted", the search field giving way
// first. A row not laid out yet (0) gets the most.
func managerSideWidths(rowW float32) (filter, search float32) {
	if rowW <= 0 {
		return managerFilterMax, managerSearchMax
	}
	box := themeTextWidth(locales.ShowDeleted()) + theme.Space(2) + 18 // the box and its gap
	spare := rowW - 2*10 - 3*10 - managerToolbarNeed() - box           // padding and gaps of the row
	search = min(max(spare-managerFilterMax, managerSearchMin), managerSearchMax)
	filter = min(max(spare-search, managerFilterMin), managerFilterMax)
	return filter, search
}
