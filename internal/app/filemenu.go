package app

import (
	"path"
	"slices"

	"finallyshell/internal/config"
	"finallyshell/internal/remotefs"
	"finallyshell/locales"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type fileMenuPlace uint8

const (
	fileMenuTable fileMenuPlace = 1 << iota
	fileMenuTree
	fileMenuBoth = fileMenuTable | fileMenuTree

	fileMenuSeparator = "-"
)

// fileTarget distinguishes the folder being browsed from the folder
// containing the entries being acted on. For a tree row those can differ.
type fileTarget struct {
	place  fileMenuPlace
	s      *Session
	in     string
	parent string
	names  []string
	entry  *remotefs.Entry // the table's single selection, when available
}

func tableFileTarget(s *Session) fileTarget {
	f := &s.files
	t := fileTarget{place: fileMenuTable, s: s, in: f.cwd, parent: f.cwd, names: f.chosenNames()}
	if e, ok := f.entry(t.names); ok {
		t.entry = &e
	}
	return t
}

func treeFileTarget(s *Session, dir string) fileTarget {
	t := fileTarget{place: fileMenuTree, s: s, in: dir}
	if dir != "/" && dir != "" {
		t.parent = path.Dir(dir)
		t.names = []string{path.Base(dir)}
	}
	return t
}

func (t fileTarget) entryPath() string {
	if t.place == fileMenuTree {
		return t.in
	}
	return path.Join(t.parent, t.names[0])
}

func (t fileTarget) canPaste() bool { return t.s.sftp != nil && t.in != "" }

func (a *App) pasteRemoteFiles(c *ui.Context, s *Session, dir string) {
	data := c.Services().ReadClipboardData(transfer.FileList, transfer.URIList)
	if files, err := data.Files(); err == nil && len(files) > 0 {
		a.upload(s, files, dir)
	}
}

type fileAction struct {
	label   func() string
	places  fileMenuPlace
	when    func(fileTarget) bool
	enabled func(fileTarget) bool
	mods    ui.Modifiers
	key     ui.Key
	run     func(*App, *ui.Context, fileTarget)
	add     func(*App, *ui.Menu, fileTarget)
}

// The map keys identify actions independently of their translated labels.
var fileActions = map[string]fileAction{
	"openFolder": {
		label: locales.OpenFolder, places: fileMenuTree,
		run: func(a *App, _ *ui.Context, t fileTarget) { a.openDir(t.s, t.in) },
	},
	"edit": {
		label: locales.Edit, places: fileMenuTable,
		when: func(t fileTarget) bool { return t.entry != nil && editable(*t.entry) },
		run:  func(a *App, _ *ui.Context, t fileTarget) { a.openRemoteFile(t.s, t.entryPath()) },
	},
	"download": {
		label: locales.Download, places: fileMenuTable,
		enabled: hasFileMenuNames,
		run: func(a *App, _ *ui.Context, t fileTarget) {
			a.downloadFrom(t.s, t.parent, t.names, "", false)
		},
	},
	"downloadTo": {
		label: locales.DownloadTo, places: fileMenuTable,
		enabled: hasFileMenuNames,
		run: func(a *App, _ *ui.Context, t fileTarget) {
			a.pickAndDownloadFrom(t.s, t.parent, t.names, false)
		},
	},
	"downloadArchive": {
		label: locales.DownloadAsArchive, places: fileMenuBoth,
		when: func(t fileTarget) bool {
			if t.place == fileMenuTree {
				return hasFileMenuNames(t)
			}
			return t.s.files.archivable(t.names)
		},
		run: func(a *App, _ *ui.Context, t fileTarget) {
			a.downloadFrom(t.s, t.parent, t.names, "", true)
		},
	},
	"copy": {
		label: locales.Copy, places: fileMenuTable, mods: ui.Cmd, key: ui.KeyC,
		enabled: func(t fileTarget) bool { return t.canPaste() && hasFileMenuNames(t) },
		run:     func(a *App, _ *ui.Context, t fileTarget) { a.copyRemoteFiles(t.s, t.names) },
	},
	"paste": {
		label: locales.RightClickPaste, places: fileMenuTable, mods: ui.Cmd, key: ui.KeyV,
		enabled: fileTarget.canPaste,
		run:     func(a *App, c *ui.Context, t fileTarget) { a.pasteRemoteFiles(c, t.s, t.in) },
	},
	"uploadFiles": {
		label: locales.UploadFiles, places: fileMenuBoth,
		run: func(a *App, _ *ui.Context, t fileTarget) { a.pickAndUpload(t.s, t.in, false) },
	},
	"uploadFolder": {
		label: locales.UploadFolder, places: fileMenuBoth,
		run: func(a *App, _ *ui.Context, t fileTarget) { a.pickAndUpload(t.s, t.in, true) },
	},
	"uploadArchive": {
		label: locales.UploadAsArchive, places: fileMenuBoth,
		run: func(a *App, _ *ui.Context, t fileTarget) { a.pickAndUploadArchive(t.s, t.in) },
	},
	"newFolder": {
		label: locales.NewFolder, places: fileMenuBoth,
		run: func(a *App, _ *ui.Context, t fileTarget) { a.askNew(t.s, t.in, opMkdir) },
	},
	"newFile": {
		label: locales.NewFile, places: fileMenuBoth,
		run: func(a *App, _ *ui.Context, t fileTarget) { a.askNew(t.s, t.in, opCreate) },
	},
	"rename": {
		label: locales.Rename, places: fileMenuBoth, key: ui.KeyF2,
		when:    fileMenuEntryOrTable,
		enabled: func(t fileTarget) bool { return t.place == fileMenuTree || t.entry != nil },
		run: func(a *App, _ *ui.Context, t fileTarget) {
			a.askRename(t.s, t.entryPath(), t.place == fileMenuTree || t.entry.IsDir())
		},
	},
	"chmod": {
		label: locales.ChangePermissions, places: fileMenuBoth,
		when:    fileMenuEntryOrTable,
		enabled: func(t fileTarget) bool { return t.place == fileMenuTree || t.entry != nil && !t.entry.Link },
		run:     func(a *App, _ *ui.Context, t fileTarget) { a.askFilePermissions(t.s, t.entryPath()) },
	},
	"delete": {
		label: locales.Delete, places: fileMenuBoth,
		when: fileMenuEntryOrTable,
		add: func(a *App, m *ui.Menu, t fileTarget) {
			a.fileDeleteMenu(m, t.s, hasFileMenuNames(t), t.place == fileMenuTable, func(quick bool) {
				if t.place == fileMenuTree {
					a.deleteFiles(t.s, t.parent, t.names, true, quick)
				} else {
					a.deleteChosen(t.s, quick)
				}
			})
		},
	},
	"refresh": {
		label: locales.Refresh, places: fileMenuBoth,
		run: func(a *App, _ *ui.Context, t fileTarget) {
			if t.in == t.s.files.cwd {
				a.openDir(t.s, t.in)
			} else {
				a.loadSubdirs(t.s, t.in)
			}
		},
	},
	"copyPath": {
		label: locales.CopyPath, places: fileMenuBoth,
		when: func(t fileTarget) bool { return t.place == fileMenuTree || len(t.names) == 1 },
		run:  func(_ *App, c *ui.Context, t fileTarget) { c.WriteClipboard(t.entryPath()) },
	},
}

func hasFileMenuNames(t fileTarget) bool { return len(t.names) > 0 }

// The table keeps actions disabled when nothing is selected. The tree
// omits actions that require a parent when its root is clicked.
func fileMenuEntryOrTable(t fileTarget) bool {
	return t.place == fileMenuTable || hasFileMenuNames(t)
}

var defaultFileMenuOrder = []string{
	"openFolder", "edit", fileMenuSeparator, "download", "downloadTo", "downloadArchive",
	fileMenuSeparator, "copy", "paste", "uploadFiles", "uploadFolder", "uploadArchive",
	fileMenuSeparator, "newFolder", "newFile",
	fileMenuSeparator, "rename", "chmod", "delete",
	fileMenuSeparator, "refresh", "copyPath",
}

// resolveFileMenuOrder keeps saved separators and unknown keys, and inserts
// new actions after their nearest predecessor in the default action order.
func resolveFileMenuOrder(saved config.Names) []string {
	if saved == "" {
		return slices.Clone(defaultFileMenuOrder)
	}
	order := saved.List()
	seen := make(map[string]bool, len(order))
	order = slices.DeleteFunc(order, func(id string) bool {
		if id == fileMenuSeparator {
			return false
		}
		duplicate := seen[id]
		seen[id] = true
		return duplicate
	})

	previous := -1
	for _, id := range defaultFileMenuOrder {
		if id == fileMenuSeparator {
			continue
		}
		index := slices.Index(order, id)
		if index < 0 {
			index = previous + 1
			order = slices.Insert(order, index, id)
		}
		previous = index
	}
	return order
}

func (a *App) fileContextMenu(m *ui.Menu, c *ui.Context, t fileTarget) {
	order := resolveFileMenuOrder(a.settings.SFTPMenuOrder)
	a.fileMenu(m, c, t, order, a.settings.SFTPMenuHidden)
}

func (a *App) fileMenu(m *ui.Menu, c *ui.Context, t fileTarget, order []string, hidden config.Names) {
	hiddenIDs := hidden.List()
	any, separator := false, false
	for _, id := range order {
		if id == fileMenuSeparator {
			separator = any
			continue
		}
		action, ok := fileActions[id]
		if !ok || action.places&t.place == 0 || slices.Contains(hiddenIDs, id) || action.when != nil && !action.when(t) {
			continue
		}
		if separator {
			m.Separator()
			separator = false
		}
		a.addFileAction(m, c, t, id, action)
		any = true
	}
}

func (a *App) addFileAction(m *ui.Menu, c *ui.Context, t fileTarget, id string, action fileAction) {
	if action.add != nil {
		action.add(a, m, t)
		return
	}
	item := m.Item(action.label()).ID("file:" + id)
	if t.place == fileMenuTable && action.key != 0 {
		item.Shortcut(action.mods, action.key)
	}
	if item.Disabled(action.enabled != nil && !action.enabled(t)).Chosen() {
		action.run(a, c, t)
	}
}

func (a *App) fileMenuOn(e ui.Element, menu func(*ui.Menu)) {
	if a.settings.SFTPQuickDelete {
		// The popover shows the shortcut on the Delete submenu row.
		e.PopoverMenu(menu)
	} else {
		e.ContextMenu(menu)
	}
}
