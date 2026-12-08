package app

import (
	"errors"
	"path"

	"finallyshell/internal/remotefs"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// fileMoveDrag is rows of the file table dragged onto a folder, to move
// them there: the row pressed, or every row chosen when it is one of
// them, of those the table shows.
type fileMoveDrag struct {
	s     *Session
	dir   string   // the folder they are in
	names []string // in the table's order
	// dirs are the paths of the folders among them, not links to
	// folders: none goes into itself or a folder inside it.
	dirs []string
}

// fileMoveRows is the file table's ListState.DragRows: what dragging
// the rows of entries drags. Nothing drags without SFTP, or while a move
// of the panel is running.
func (a *App) fileMoveRows(s *Session, entries []remotefs.Entry) func(rows []int) any {
	f := &s.files
	return func(rows []int) any {
		if s.sftp == nil || f.cwd == "" || f.moving {
			return nil
		}
		d := &fileMoveDrag{s: s, dir: f.cwd}
		for _, r := range rows {
			if r < 0 || r >= len(entries) {
				continue
			}
			e := entries[r]
			d.names = append(d.names, e.Name)
			if e.IsDir() && !e.Link {
				d.dirs = append(d.dirs, path.Join(f.cwd, e.Name))
			}
		}
		if len(d.names) == 0 {
			return nil
		}
		return d
	}
}

// takes reports whether the folder to of s takes d: not the folder they
// are in, nor one of them, nor a folder inside one of them.
func (d *fileMoveDrag) takes(s *Session, to string) bool {
	if d == nil || d.s != s || s.sftp == nil || s.files.moving || to == "" || path.Clean(to) == d.dir {
		return false
	}
	to = path.Clean(to)
	for _, n := range d.names {
		if to == path.Join(d.dir, n) {
			return false
		}
	}
	for _, p := range d.dirs {
		if within(to, p) {
			return false
		}
	}
	return true
}

// moveTarget makes e take rows of the file table of s dropped on it, to
// move them into the folder to, and reports whether rows it would take
// are over it, for showing it would. The panel's hint names the folder.
func (a *App) moveTarget(e ui.Element, s *Session, to string) bool {
	if d, ok := ui.Drop[*fileMoveDrag](e); ok && d.takes(s, to) {
		a.moveFiles(s, d, to)
	}
	d, ok := ui.DragOver[*fileMoveDrag](e)
	if ok && d.takes(s, to) {
		s.files.moveHint = to
		return true
	}
	return false
}

// moveHighlight shows that the rows dragged over e would go into it, as
// a folder taking files from the system's file manager shows it.
func moveHighlight(e ui.Element) {
	e.Border(2, theme.Accent).Background(theme.Accent.Alpha(0.06))
}

// folderCell builds the cell of a folder row of the file table: it fills
// the cell, padding and all, so that every column of the row takes rows
// dropped on it, and the whole row shows they would go in.
func (a *App) folderCell(c *ui.Context, s *Session, e remotefs.Entry, col int, content func()) {
	t := c.Theme()
	// The table's own padding of a cell.
	padY, padX := t.Space(1.5), t.Space(2.5)
	cell := ui.Row(c).Grow(1).MinWidth(0).AlignSelf(ui.Stretch).AlignItems(ui.Center).
		Margin(-padY, -padX).Padding(padY, padX)
	if fileColumns()[col].Align == ui.End {
		cell.Justify(ui.End)
	}
	f := &s.files
	// Only the cell under the pointer knows the rows are over it.
	if a.moveTarget(cell, s, path.Join(f.cwd, e.Name)) {
		f.moveRow = e.Name
	}
	if f.moveRowShown == e.Name || f.moveRow == e.Name {
		cell.Background(theme.Accent.Alpha(0.12)).BorderWidth(2, 0, 2, 0).BorderColor(theme.Accent)
	}
	cell.Children(content)
}

// moveFrameDone builds the frame again when the folder row the rows
// dragged are over changed, for every cell of it to show it.
func (a *App) moveFrameDone(c *ui.Context, f *fileState) {
	if f.moveRow != f.moveRowShown {
		f.moveRowShown = f.moveRow
		c.Invalidate()
	}
}

// fileMoveFailure is an item a move could not move, and why.
type fileMoveFailure struct {
	name string
	err  error
}

// fileMoveReport tells which items a move left where they were.
type fileMoveReport struct {
	sess   *Session
	to     string
	moved  int
	failed []fileMoveFailure
}

// moveFiles moves the items d drags into the folder to, off the UI
// thread. Those whose name is taken there by a file wait for the answer
// to the question before replacing it; the others move at once. What
// could not move is reported, and the panel shows the folders again.
func (a *App) moveFiles(s *Session, d *fileMoveDrag, to string) {
	a.runMove(s, d.dir, d.names, to, false, nil, 0)
}

// runMove moves names of the folder from into to, with replace for those
// whose name is taken by a file; failed are the items that did not move
// before, and moved how many did.
func (a *App) runMove(s *Session, from string, names []string, to string, replace bool, failed []fileMoveFailure, moved int) {
	f := &s.files
	sc := s.sftp
	if sc == nil || f.moving {
		return
	}
	f.moving = true
	go func() {
		errs := remotefs.Move(sc, from, names, to, replace)
		a.post(func() {
			f.moving = false
			if s.sftp != sc {
				// Another connection: what it shows is its own.
				return
			}
			var gone, taken []string
			for i, err := range errs {
				var exists *remotefs.ExistsError
				switch {
				case err == nil:
					gone = append(gone, names[i])
				case !replace && errors.As(err, &exists):
					taken = append(taken, names[i])
				default:
					failed = append(failed, fileMoveFailure{names[i], err})
				}
			}
			moved += len(gone)
			a.filesMoved(s, from, gone, to)
			report := func() {
				if len(failed) > 0 {
					a.moveReport = &fileMoveReport{sess: s, to: to, moved: moved, failed: failed}
				}
			}
			if len(taken) == 0 {
				report()
				return
			}
			a.askReplace(&replaceQuestion{count: len(taken), dir: to, sess: s,
				yes: func() { a.runMove(s, from, taken, to, true, failed, moved) },
				no:  report,
			})
		})
	}()
}

// filesMoved shows the panel of s as a move of names from the folder
// from into to left it: the tree's folders that moved follow them, and
// the folders it changed are read again.
func (a *App) filesMoved(s *Session, from string, names []string, to string) {
	f := &s.files
	cwd := f.cwd
	for _, n := range names {
		old, now := path.Join(from, n), path.Join(to, n)
		f.treeMoved(old, now)
		if within(cwd, old) {
			// The panel went into it while it moved.
			cwd = now + cwd[len(old):]
		}
	}
	if len(names) == 0 {
		return
	}
	for _, dir := range []string{from, to} {
		if _, loaded := f.subdirs[dir]; loaded && dir != cwd {
			a.loadSubdirs(s, dir)
		}
	}
	if cwd != "" {
		a.openDir(s, cwd)
	}
}

// moveErrorText is what the report says of why an item did not move.
func moveErrorText(name string, err error) string {
	var folder *remotefs.FolderExistsError
	switch {
	case errors.Is(err, remotefs.ErrMoveIntoItself):
		return locales.MoveIntoItself()
	case errors.As(err, &folder):
		return locales.MoveFolderExists(name)
	}
	return fileOpErrorText(err)
}

// moveReportDialog shows a.moveReport, in the window of its session's
// panel.
func (a *App) moveReportDialog(c *ui.Context) {
	r := a.moveReport
	if r == nil || !a.dialogHere(r.sess) {
		return
	}
	open := true
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(440).Gap(12).Children(func() {
			ui.Text(c, locales.MoveFailedTitle(len(r.failed))).FontSize(16).Bold()
			ui.Scroll(c).MaxHeight(240).Children(func() {
				ui.Column(c).Gap(6).Children(func() {
					for _, x := range r.failed {
						ui.Column(c).Gap(2).Children(func() {
							ui.Text(c, x.name).Bold().MaxLines(2)
							ui.Text(c, moveErrorText(x.name, x.err)).TextColor(theme.Danger).MaxLines(3)
						})
					}
				})
			})
			if r.moved > 0 {
				ui.Text(c, locales.MoveOthersMoved(r.moved, r.to))
			}
			ui.Row(c).Justify(ui.End).Children(func() {
				if ui.PrimaryButton(c, locales.Ok()).AutoFocus().Clicked() {
					open = false
				}
			})
		})
	})
	if !open && a.moveReport == r {
		a.moveReport = nil
	}
}
