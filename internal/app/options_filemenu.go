package app

import (
	"slices"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

type fileMenuOptionRow struct {
	id        string
	index     int // index in the order, including unknown keys
	separator int // distinguishes separator rows from one another
}

func (a *App) fileMenusPage(c *ui.Context) {
	order := resolveFileMenuOrder(a.settings.SFTPMenuOrder)
	rows := make([]fileMenuOptionRow, 0, len(order))
	separators := 0
	for i, id := range order {
		switch {
		case id == fileMenuSeparator:
			separators++
			rows = append(rows, fileMenuOptionRow{id, i, separators})
		case fileActions[id].label != nil:
			rows = append(rows, fileMenuOptionRow{id, i, 0})
		}
	}

	list := &a.fileMenuOptions
	list.Key = func(i int) any {
		row := rows[i]
		if row.id == fileMenuSeparator {
			return row.separator
		}
		return row.id
	}
	list.Label = func(i int) string {
		if id := rows[i].id; id != fileMenuSeparator {
			return fileActions[id].label()
		}
		return locales.SftpMenuSeparator()
	}
	list.Reorder = func(from []int, to int) {
		before := len(order)
		if to < len(rows) {
			before = rows[to].index
		}
		a.moveFileMenuItem(order, rows[from[0]].index, before)
	}
	ui.Column(c).Height(320).Border(1, theme.Border).Radius(6).Clip().Children(func() {
		ui.List(c, list, len(rows), func(i int) {
			row := rows[i]
			line := ui.Row(c).Padding(5, 9).Gap(8).AlignItems(ui.Center)
			line.ContextMenu(func(m *ui.Menu) {
				if m.Item(locales.SftpMenuMoveUp()).Disabled(i == 0).Chosen() {
					a.moveFileMenuItem(order, row.index, rows[i-1].index)
				}
				if m.Item(locales.SftpMenuMoveDown()).Disabled(i+1 == len(rows)).Chosen() {
					a.moveFileMenuItem(order, row.index, rows[i+1].index+1)
				}
				if row.id == fileMenuSeparator && m.Item(locales.SftpMenuRemoveSeparator()).Chosen() {
					a.saveFileMenuOrder(slices.Delete(slices.Clone(order), row.index, row.index+1))
				}
			})
			line.Children(func() {
				ui.Icon(c, icons.Get("grip-vertical")).FontSize(14).TextColor(theme.TextMuted)
				if row.id == fileMenuSeparator {
					line.Focusable().Label(locales.SftpMenuSeparator())
					widgets.Muted(c, locales.SftpMenuSeparator())
					ui.Box(c).Height(1).Grow(1).Background(theme.Border)
					return
				}
				action := fileActions[row.id]
				show := !a.settings.SFTPMenuHidden.Has(row.id)
				if ui.Checkbox(c, &show, action.label()).Grow(1).Changed() {
					a.changeSettings(func() {
						a.settings.SFTPMenuHidden = a.settings.SFTPMenuHidden.Toggle(row.id)
					})
				}
				widgets.Muted(c, fileMenuPlaceLabel(action.places)).FontSize(12)
			})
		}).Grow(1).Label(locales.OptionsSftpMenus())
	})
	ui.Row(c).Gap(8).Children(func() {
		if ui.Button(c, locales.SftpMenuAddSeparator()).Clicked() {
			a.saveFileMenuOrder(append(order, fileMenuSeparator))
			list.ScrollTo(len(rows), ui.End)
		}
		if ui.Button(c, locales.LayoutRestoreDefaults()).
			Disabled(a.settings.SFTPMenuOrder == "" && a.settings.SFTPMenuHidden == "").Clicked() {
			a.changeSettings(func() {
				a.settings.SFTPMenuOrder = ""
				a.settings.SFTPMenuHidden = ""
			})
			list.ScrollTo(0, ui.Start)
		}
	})
}

func fileMenuPlaceLabel(place fileMenuPlace) string {
	switch place {
	case fileMenuTable:
		return locales.SftpMenuFileList()
	case fileMenuTree:
		return locales.SftpMenuFolderTree()
	default:
		return locales.SftpMenuBothPlaces()
	}
}

func (a *App) moveFileMenuItem(order []string, from, before int) {
	id := order[from]
	order = slices.Delete(slices.Clone(order), from, from+1)
	if before > from {
		before--
	}
	a.saveFileMenuOrder(slices.Insert(order, before, id))
}

func (a *App) saveFileMenuOrder(order []string) {
	a.changeSettings(func() { a.settings.SFTPMenuOrder = config.NewNames(order...) })
}
