package app

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"finallyshell/internal/remotefs"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// fileState is the file panel of a session.
type fileState struct {
	cwd         string
	pathEdit    string
	pathEditing bool
	listRequest uint64
	// entries are the folder's files, in the table's sort order; shown are
	// the rows the table shows, those of entries the search lets through
	// (rows derives them). row, the keyboard cursor, is an index into shown,
	// and chosen names only rows in shown.
	entries    []remotefs.Entry
	shown      []remotefs.Entry
	search     fileSearch
	loading    bool
	err        error
	table      ui.ListState
	sort       ui.SortOrder
	sortedBy   ui.SortOrder
	sortLocale string
	chosen     ui.Selection[string] // names in cwd
	row        int
	focusTable bool // give the table the keyboard focus once it is built

	// reveal is a name to choose in the table once cwd is read again: a
	// file just renamed or made.
	reveal string

	// moving is set while a move by dragging runs; moveHint is the
	// folder the rows dragged would go into, as the frame found it, and
	// moveRow the folder row of the table they are over, which the frame
	// after shows in all its cells (moveRowShown).
	moving                bool
	moveHint              string
	moveRow, moveRowShown string

	tree     ui.OutlineState[string]
	treeRow  int
	subdirs  map[string][]string // the directories in each loaded directory
	treeBusy map[string]bool
}

type sftpError struct{ err error }

func (e *sftpError) Error() string { return "sftp: " + e.err.Error() }

type dirError struct {
	dir string
	err error
}

func (e *dirError) Error() string { return e.dir + ": " + e.err.Error() }

func fileErrorText(err error) string {
	switch e := err.(type) {
	case *sftpError:
		return locales.SftpUnavailable(e.err.Error())
	case *dirError:
		return locales.CannotOpenFolder(e.dir, e.err.Error())
	}
	return err.Error()
}

func (f *fileState) init() {
	f.subdirs = map[string][]string{}
	f.treeBusy = map[string]bool{}
	f.row = -1
	f.sort = ui.SortOrder{Column: "name"}
	f.treeRow = -1
	f.tree.Open.Add("/")
}

// chosenNames are the names of the rows chosen in the table, in the
// order it shows them.
func (f *fileState) chosenNames() []string {
	var names []string
	for _, e := range f.rows() {
		if f.chosen.Has(e.Name) {
			names = append(names, e.Name)
		}
	}
	return names
}

// openDir lists dir in the table and makes it the current directory.
func (a *App) openDir(s *Session, dir string) { a.listDir(s, dir, false) }

// listDir is openDir; quiet leaves the panel as it was, with no error,
// when dir can't be read, as when it follows the shell into a folder
// SFTP can't open.
func (a *App) listDir(s *Session, dir string, quiet bool) {
	if s.sftp == nil {
		return
	}
	f := &s.files
	if !path.IsAbs(dir) {
		dir = path.Join("/", f.cwd, dir)
	}
	dir = path.Clean(dir)
	f.listRequest++
	request := f.listRequest
	f.loading = true
	if !quiet {
		f.err = nil
		if !a.settings.FilePathBreadcrumbs {
			f.pathEdit = dir
		}
	}
	sc := s.sftp
	go func() {
		entries, err := remotefs.ReadDir(sc, dir)
		a.post(func() {
			// The connection can change, and another request can also
			// supersede this one on the same connection.
			if s.sftp != sc || f.listRequest != request {
				return
			}
			a.dirLoaded(s, dir, entries, err, quiet)
		})
	}()
}

func (a *App) dirLoaded(s *Session, dir string, entries []remotefs.Entry, err error, quiet bool) {
	f := &s.files
	f.loading = false
	if err != nil {
		if !quiet {
			f.err = &dirError{dir, err}
			if !a.settings.FilePathBreadcrumbs {
				f.pathEdit = f.cwd
			}
		}
		return
	}
	f.err = nil
	f.setEntries(dir, entries)
	if f.reveal != "" && !slices.ContainsFunc(f.shown, func(e remotefs.Entry) bool { return e.Name == f.reveal }) &&
		slices.ContainsFunc(f.entries, func(e remotefs.Entry) bool { return e.Name == f.reveal }) {
		// The file just made or renamed doesn't match the search:
		// show the whole folder rather than hide it.
		f.closeSearch()
		f.rows()
	}
	if i := slices.IndexFunc(f.shown, func(e remotefs.Entry) bool { return e.Name == f.reveal }); f.reveal != "" && i >= 0 {
		f.chosen.Clear()
		f.chosen.Add(f.reveal)
		f.row = i
		f.table.ScrollIntoView(i)
	}
	f.reveal = ""
	// Open the tree down to the directory.
	for p := dir; ; p = path.Dir(p) {
		f.tree.Open.Add(p)
		if p == "/" {
			break
		}
	}
	for p := path.Dir(dir); p != "/" && f.subdirs[p] == nil; p = path.Dir(p) {
		a.loadSubdirs(s, p)
	}
	if dir != "/" && f.subdirs["/"] == nil {
		a.loadSubdirs(s, "/")
	}
}

// refreshIfShowing lists dir again when the session shows it.
func (a *App) refreshIfShowing(s *Session, dir string) {
	if s.files.cwd == dir {
		a.openDir(s, dir)
	}
	delete(s.files.subdirs, dir)
}

// loadSubdirs reads the directories in dir, for the tree.
func (a *App) loadSubdirs(s *Session, dir string) {
	f := &s.files
	if s.sftp == nil || f.treeBusy[dir] {
		return
	}
	f.treeBusy[dir] = true
	sc := s.sftp
	go func() {
		entries, err := remotefs.ReadDir(sc, dir)
		a.post(func() {
			if s.sftp != sc {
				return
			}
			delete(f.treeBusy, dir)
			if err != nil {
				f.subdirs[dir] = []string{}
				return
			}
			f.subdirs[dir] = dirNames(dir, entries)
		})
	}()
}

func dirNames(dir string, entries []remotefs.Entry) []string {
	names := []string{}
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, path.Join(dir, e.Name))
		}
	}
	return names
}

func entryKind(e remotefs.Entry) string {
	switch {
	case e.IsDir():
		return locales.KindFolder()
	case e.Broken:
		return locales.KindBrokenLink()
	case e.Link:
		return locales.KindLink()
	}
	if ext := path.Ext(e.Name); len(ext) > 1 && len(ext) <= 8 && strings.Trim(ext[1:], "0123456789") != "" {
		return locales.KindExtFile(strings.ToUpper(ext[1:]))
	}
	return locales.KindFile()
}

func fileColumns() []ui.TableColumn {
	return []ui.TableColumn{
		{ID: "name", Title: locales.ColName(), MinWidth: 160, Sortable: true},
		{ID: "size", Title: locales.ColSize(), Width: 90, Align: ui.End, Sortable: true},
		{ID: "type", Title: locales.ColType(), Width: 90, Sortable: true},
		{ID: "modified", Title: locales.ColModified(), Width: 140, Sortable: true},
		{ID: "perms", Title: locales.ColPermissions(), Width: 120, Sortable: true},
		{ID: "owner", Title: locales.ColOwner(), Width: 96},
	}
}

// filePanel browses the active session's server over SFTP.
func (a *App) filePanel(c *ui.Context) {
	s := a.connSession()
	if s == nil || s.isNewTab() {
		return
	}
	if s.isLocal() {
		localUnavailable(c)
		return
	}
	f := &s.files
	f.moveHint, f.moveRow = "", ""
	defer a.moveFrameDone(c, f)
	ui.Column(c.Key(s.ID)).Grow(1).Children(func() {
		toolbar := ui.Row(c).Padding(4, 8).Gap(4).BorderWidth(0, 0, 1, 0).BorderColor(colors.line)
		if a.settings.FilePathBreadcrumbs {
			toolbar.AlignItems(ui.Center)
		}
		toolbar.Children(func() {
			a.filePathBar(c, s)
			a.fileSearchField(c, s)
			up := widgets.IconButton(c, "arrow-up", locales.ParentFolder())
			if f.cwd != "" && a.moveTarget(up, s, path.Dir(f.cwd)) {
				moveHighlight(up)
			}
			if up.Clicked() && f.cwd != "" {
				a.openDir(s, path.Dir(f.cwd))
			}
			if widgets.IconButton(c, "refresh-cw", locales.Refresh()).Clicked() && f.cwd != "" {
				a.openDir(s, f.cwd)
			}
			if widgets.IconButton(c, "house", locales.HomeFolder()).Clicked() && s.sftp != nil {
				if home, err := s.sftp.Getwd(); err == nil {
					a.openDir(s, home)
				}
			}
			a.followButton(c, s)
			ui.Box(c).Size(1, 16).Background(colors.line).Margin(0, 4)
			// Their context menus also have the archive transfers.
			uploadMenu := func(m *ui.Menu) {
				t := fileTarget{place: fileMenuTable, s: s, in: f.cwd}
				a.fileMenu(m, c, t, []string{"uploadFiles", "uploadFolder", "uploadArchive"}, "")
			}
			if widgets.IconButton(c, "upload", locales.UploadFiles()).ContextMenu(uploadMenu).Clicked() {
				a.pickAndUpload(s, f.cwd, false)
			}
			if widgets.IconButton(c, "folder-up", locales.UploadFolder()).ContextMenu(uploadMenu).Clicked() {
				a.pickAndUpload(s, f.cwd, true)
			}
			names := f.chosenNames()
			dl := widgets.IconButton(c, "download", locales.Download())
			dl.ContextMenu(func(m *ui.Menu) {
				a.fileMenu(m, c, tableFileTarget(s), []string{"download", "downloadTo", "downloadArchive"}, "")
			})
			if len(names) == 0 {
				dl.Opacity(0.4)
			}
			if dl.Clicked() && len(names) > 0 {
				a.download(s, names, "")
			}
			if f.loading || f.moving {
				ui.Spinner(c)
			}
			ui.Box(c).Size(1, 16).Background(colors.line).Margin(0, 4)
			a.downloadsButton(c)
		})
		if f.err != nil {
			ui.Text(c, fileErrorText(f.err)).TextColor(theme.Danger).Padding(4, 10)
		}
		split := ui.Split(c, &a.treeWidth, func() { a.dirTree(c, s) }, func() { a.fileTable(c, s) }).SplitReset(defaultTreeWidth).Grow(1)
		a.splitMoved(c, split, &a.treeWidth, treeLimits)
	})
}

// dropZone makes e take files dropped from the system's file manager, to
// upload them into dir, and outlines it while they are over it.
func (a *App) dropZone(e ui.Element, s *Session, dir string) {
	if files := e.DroppedFiles(); len(files) > 0 && dir != "" {
		a.upload(s, files, dir)
	}
	if e.FileDragOver() && dir != "" {
		e.Border(2, theme.Accent).Background(theme.Accent.Alpha(0.06))
	}
}

func (a *App) dirTree(c *ui.Context, s *Session) {
	f := &s.files
	f.tree.List.Selected = &f.treeRow
	tree := ui.Outline(c, &f.tree, []string{"/"}, func(dir string) []string {
		subs, loaded := f.subdirs[dir]
		if !loaded {
			if f.tree.Open.Has(dir) {
				a.loadSubdirs(s, dir)
			}
			return []string{}
		}
		if len(subs) == 0 {
			return nil
		}
		return subs
	}, func(dir string) {
		row := ui.Row(c).Gap(5).Grow(1).Radius(4)
		a.dropZone(row, s, dir)
		if a.moveTarget(row, s, dir) {
			moveHighlight(row)
		}
		a.fileMenuOn(row, func(m *ui.Menu) {
			a.fileContextMenu(m, c, treeFileTarget(s, dir))
		})
		row.Children(func() {
			name := path.Base(dir)
			// "/" is a folder like any other, not a workspace's root,
			// which themes give an icon of its own.
			a.fileIcon(c, name, true, f.tree.Open.Has(dir), false)
			t := ui.Text(c, name).SingleLine()
			if dir == f.cwd {
				t.Bold()
			}
		})
	}).Fill()
	if tree.Changed() {
		if dir := f.tree.Item(f.treeRow); dir != "" && dir != f.cwd {
			a.openDir(s, dir)
		}
	}
}

func (a *App) fileTable(c *ui.Context, s *Session) {
	f := &s.files
	entries := f.rows()
	f.table.Selected = &f.row
	f.table.Sort = &f.sort
	// Sorted again, the list shows the rows that now come first where it
	// is scrolled, rather than following the row that was at its top.
	f.table.KeepOffset = true
	f.table.Selection = &f.chosen
	f.table.Key = func(i int) any { return entries[i].Name }
	f.table.Label = func(i int) string { return entries[i].Name }
	f.table.DragRows = a.fileMoveRows(s, entries)
	zone := ui.Column(c).Fill()
	a.dropZone(zone, s, f.cwd)
	over := zone.FileDragOver() && f.cwd != ""
	zone.Children(func() {
		t := ui.Table(c, &f.table, fileColumns(), len(entries), func(row, col int) {
			e := entries[row]
			if e.IsDir() {
				// A folder, or a link to one, takes rows dropped on it.
				a.folderCell(c, s, e, col, func() { a.fileCell(c, f, e, col) })
				return
			}
			a.fileCell(c, f, e, col)
		}).Grow(1)
		if f.focusTable && f.table.Focus(c) {
			f.focusTable = false
		}
		if len(entries) == 0 && len(f.entries) > 0 {
			// The search hides every row: say so, under the header.
			widgets.Muted(c, locales.NoMatchingFiles()).Attach(ui.AnchorTop, ui.AnchorTop).Top(40)
		}
		// A double click or Enter opens a folder, or a file in the editor.
		if t.Submitted() && f.row >= 0 && f.row < len(entries) {
			if e := entries[f.row]; e.IsDir() {
				a.openDir(s, path.Join(f.cwd, e.Name))
			} else if editable(e) {
				a.openRemoteFile(s, path.Join(f.cwd, e.Name))
			}
		}
		// Handle the shortcut only with the table's focus.
		if s.sftp != nil && f.cwd != "" && f.table.Shortcut(c, ui.Cmd, ui.KeyV) && !c.ShortcutRepeated() {
			a.pasteRemoteFiles(c, s, f.cwd)
		}
		// F2 renames the row chosen; Delete, or Cmd+Backspace as in
		// Finder, deletes those chosen.
		rename := f.table.Shortcut(c, 0, ui.KeyF2)
		del := f.table.Shortcut(c, 0, ui.KeyDelete)
		del = f.table.Shortcut(c, ui.Cmd, ui.KeyBackspace) || del
		if e, ok := f.entry(f.chosenNames()); ok && rename {
			a.askRename(s, path.Join(f.cwd, e.Name), e.IsDir())
		}
		if del && f.chosen.Len() > 0 {
			a.deleteChosen(s, false)
		}
		if f.table.Shortcut(c, ui.Cmd, ui.KeyC) && !c.ShortcutRepeated() {
			a.copyRemoteFiles(s, f.chosenNames())
		}
		a.fileMenuOn(t, func(m *ui.Menu) {
			a.fileContextMenu(m, c, tableFileTarget(s))
		})
		if hint := f.moveHint; hint != "" {
			ui.Text(c, locales.DropToMove(hint)).Padding(6, 12).Radius(6).
				Background(theme.Accent).TextColor(theme.AccentText).
				Attach(ui.AnchorBottom, ui.AnchorBottom).Bottom(12)
		} else if over {
			ui.Text(c, locales.DropToUpload(f.cwd)).Padding(6, 12).Radius(6).
				Background(theme.Accent).TextColor(theme.AccentText).
				Attach(ui.AnchorBottom, ui.AnchorBottom).Bottom(12)
		}
	})
}

// fileCell builds the cell of e in the column col of the file table.
func (a *App) fileCell(c *ui.Context, f *fileState, e remotefs.Entry, col int) {
	switch col {
	case 0:
		// A chosen row keeps the table's text color, which shows on
		// the accent.
		chosen := f.chosen.Has(e.Name)
		ui.Row(c).Gap(6).Children(func() {
			a.entryIcon(c, e)
			name := ui.Text(c, e.Name).SingleLine()
			if e.Broken && !chosen {
				name.TextColor(theme.Danger)
			}
			if e.Target != "" {
				// As ls -l shows it; cut before the name.
				target := ui.Text(c, "→ "+e.Target).SingleLine().Shrink(1).MinWidth(0)
				if !chosen {
					target.TextColor(theme.TextMuted)
				}
			}
		})
	case 1:
		// A broken link has no file to measure.
		if !e.IsDir() && !e.Broken {
			ui.Text(c, formatSize(e.Size))
		}
	case 2:
		ui.Text(c, entryKind(e)).SingleLine()
	case 3:
		ui.Text(c, e.ModTime.Format("2006/01/02 15:04")).SingleLine()
	case 4:
		ui.Text(c, e.Mode.Perm().String()).Font("monospace")
	case 5:
		ui.Text(c, fmt.Sprintf("%d/%d", e.UID, e.GID))
	}
}
