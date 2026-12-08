package app

import (
	"cmp"
	"slices"
	"strings"

	"finallyshell/internal/remotefs"

	"github.com/egoist/mygo/i18n"
)

func (f *fileState) needsSort() bool {
	return f.sort != f.sortedBy || f.sort.Column == "" ||
		f.sort.Column == "type" && f.sortLocale != i18n.Locale()
}

// cursorName is the name of the row the keyboard cursor is on, in the
// rows as they were last derived; in f.entries when no rows were derived
// from them yet, as when a test sets them.
func (f *fileState) cursorName() string {
	rows := f.shown
	if !sameEntries(f.search.shownFrom, f.entries) {
		rows = f.entries
	}
	if f.row >= 0 && f.row < len(rows) {
		return rows[f.row].Name
	}
	return ""
}

// setEntries keeps the cursor on the same name when refreshing. Another
// folder starts with nothing chosen and no search. The tree gets ReadDir's
// name order before the table applies its own sort.
func (f *fileState) setEntries(dir string, entries []remotefs.Entry) {
	cursor := f.cursorName()
	if dir != f.cwd {
		f.chosen.Clear()
		cursor = ""
		f.closeSearch()
	}
	f.cwd, f.entries = dir, entries
	if !f.pathEditing {
		f.pathEdit = dir
	}
	f.subdirs[dir] = dirNames(dir, entries)
	f.sortKeeping(cursor)
}

// sortEntries runs only after a header changes or a directory is read,
// keeping selection and the keyboard cursor attached to file names. The
// rows are derived again from the sorted entries.
func (f *fileState) sortEntries() { f.sortKeeping(f.cursorName()) }

// sortKeeping is sortEntries, putting the cursor on the row named cursor.
func (f *fileState) sortKeeping(cursor string) {
	if f.sort.Column == "" {
		f.sort.Column = "name"
	}
	// Comparisons reuse folded keys instead of allocating lowercase text
	// repeatedly on the UI thread. Sort lightweight indices to avoid
	// moving full entries or hashing names at every comparison.
	order := make([]int, len(f.entries))
	names := make([]string, len(f.entries))
	for i, e := range f.entries {
		order[i], names[i] = i, strings.ToLower(e.Name)
	}
	type kindKey struct{ label, folded string }
	var kinds []kindKey
	if f.sort.Column == "type" {
		kinds = make([]kindKey, len(f.entries))
		for i, e := range f.entries {
			label := entryKind(e)
			kinds[i] = kindKey{label, strings.ToLower(label)}
		}
	}
	nameOrder := func(x, y int) int {
		return fileTextOrder(f.entries[x].Name, f.entries[y].Name, names[x], names[y])
	}
	// Complete file-name ties make the order deterministic for distinct
	// directory entries, so an unstable sorter need not shuffle ties.
	slices.SortFunc(order, func(xi, yi int) int {
		x, y := &f.entries[xi], &f.entries[yi]
		if x.IsDir() != y.IsDir() {
			if x.IsDir() {
				return -1
			}
			return 1
		}
		var n int
		switch f.sort.Column {
		case "size":
			// Folders and broken links have no displayed file size.
			if x.IsDir() {
				return nameOrder(xi, yi)
			}
			if x.Broken != y.Broken {
				if x.Broken {
					return 1
				}
				return -1
			}
			if !x.Broken {
				n = cmp.Compare(x.Size, y.Size)
			}
		case "modified":
			n = x.ModTime.Compare(y.ModTime)
		case "type":
			xk, yk := kinds[xi], kinds[yi]
			n = fileTextOrder(xk.label, yk.label, xk.folded, yk.folded)
		case "perms":
			n = cmp.Compare(x.Mode.Perm(), y.Mode.Perm())
		default:
			return sortDir(nameOrder(xi, yi), f.sort)
		}
		if n != 0 {
			return sortDir(n, f.sort)
		}
		return nameOrder(xi, yi)
	})
	sorted := make([]remotefs.Entry, len(f.entries))
	for i, row := range order {
		sorted[i] = f.entries[row]
	}
	// Keep the backing array, which shown may share: rows then knows the
	// rows derived from it are current.
	copy(f.entries, sorted)
	f.sortedBy = f.sort
	f.sortLocale = i18n.Locale()
	f.deriveRows(cursor)
}

func fileTextOrder(x, y, foldedX, foldedY string) int {
	if n := strings.Compare(foldedX, foldedY); n != 0 {
		return n
	}
	return strings.Compare(x, y)
}
