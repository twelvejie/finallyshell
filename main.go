// Finallyshell is an SSH client laid out as FinalShell, with its session
// tabs down the side.
package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"finallyshell/internal/agent"
	"finallyshell/internal/app"
	"finallyshell/internal/config"
	"finallyshell/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// platform is the system, as the app asks it for windows, dialogs,
// folders and the language. Its methods run on the UI thread, apart from
// Post and the dialogs, which the app calls from goroutines.
type platform struct {
	win     *mygo.Window // the main window
	windows map[app.WindowKind]*childWindow
	tray    *mygo.Tray // while the main window is hidden in the tray
	// focused is the kinds of the open windows, the one focused last
	// first (WindowOrder).
	focused []app.WindowKind
}

// childWindow is an open secondary window, or a main window after the
// first.
type childWindow struct {
	win     *mygo.Window
	title   func() string
	closing bool // the app is closing it
	// main tells a main window after the first, which hides to the tray
	// with the first; hidden that it is hidden there now.
	main, hidden bool
}

// Post runs fn on the UI thread and redraws every window: the state fn
// changes may show in any of them.
func (p *platform) Post(fn func()) {
	p.win.Update(func() {
		fn()
		p.redrawChildren()
	})
}

func (p *platform) Redraw() {
	p.win.Invalidate()
	p.redrawChildren()
}

func (p *platform) redrawChildren() {
	for _, w := range p.windows {
		w.win.Invalidate()
	}
}

func (p *platform) OpenWindow(spec app.WindowSpec, view func(c *ui.Context), closed func()) {
	parent := p.win
	if w := p.windows[spec.Parent]; spec.Parent != "" && w != nil {
		parent = w.win
	}
	opts := secondaryWindowOptions(spec, parent, parent.Bounds())
	if at := spec.At; at != nil && !onWayland() {
		pt := mygo.Point{X: int(at.X), Y: int(at.Y)}
		workArea := mygo.Screen.DisplayNearestPoint(pt).WorkArea
		opts.X, opts.Y = placeAt(pt, mygo.Size{Width: spec.Width, Height: spec.Height},
			parent.Bounds(), parent.ContentBounds(), workArea)
	}
	opts.Content = ui.View(view)
	win := mygo.NewWindow(opts)
	child := &childWindow{win: win, title: spec.Title, main: spec.Main}
	p.windows[spec.Kind] = child
	p.focused = append(p.focused, spec.Kind)
	win.OnFocus(func() { p.focus(spec.Kind) })
	if spec.LeftFullScreen != nil {
		win.OnLeaveFullScreen(spec.LeftFullScreen)
	}
	// The window may ask first, as the editor does with unsaved changes,
	// when the user closes it; the app closing it does not ask.
	win.OnClose(func(e *mygo.CloseEvent) {
		if !child.closing && spec.CloseRequested != nil && !spec.CloseRequested() {
			e.PreventDefault()
		}
	})
	win.OnClosed(func() {
		if w := p.windows[spec.Kind]; w != nil && w.win == win {
			delete(p.windows, spec.Kind)
			p.focused = slices.DeleteFunc(p.focused, func(k app.WindowKind) bool { return k == spec.Kind })
		}
		closed()
	})
}

// secondaryWindowOptions are the options a secondary window opens with,
// over parent, whose bounds are given. It is centered over the parent, as
// dialogs are, rather than on the screen; a sheet (Modal on macOS) and
// Wayland place it themselves. A window owned by its parent stays above
// it, closes with it and cannot be minimized, as a dialog. A top-level
// window is beside the main one, not above it: it has no owner, is not
// modal and can be minimized, and whichever window is clicked comes to
// the front. A Cascade window, as a new main window, opens offset from
// the parent's corner instead, as a browser's new window does.
func secondaryWindowOptions(spec app.WindowSpec, parent *mygo.Window, bounds mygo.Rectangle) mygo.WindowOptions {
	opts := mygo.WindowOptions{
		Title:          spec.Title(),
		Width:          spec.Width,
		Height:         spec.Height,
		UseContentSize: true,
		MinWidth:       spec.MinWidth,
		MinHeight:      spec.MinHeight,
		X:              bounds.X + (bounds.Width-spec.Width)/2,
		Y:              bounds.Y + (bounds.Height-spec.Height)/2,
	}
	if spec.Cascade {
		opts.X, opts.Y = bounds.X+cascadeOffset, bounds.Y+cascadeOffset
	}
	if !spec.TopLevel {
		opts.Parent = parent
		opts.Modal = spec.Modal
		opts.DisableMinimize = true
	}
	return opts
}

// placeAt is where a window whose content is size opens with its
// content's corner at the point at (WindowSpec.At), kept on workArea: the
// corner of the whole window, which MyGo takes. Its title bar and borders
// are taken to be as thick as those of parent, whose bounds and content
// bounds are given, as the new window's are not known before it opens.
// MyGo centers a window opening at (0, 0): one placed there opens a DIP
// lower.
func placeAt(at mygo.Point, size mygo.Size, parent, parentContent, workArea mygo.Rectangle) (x, y int) {
	left, top := parentContent.X-parent.X, parentContent.Y-parent.Y
	w := size.Width + parent.Width - parentContent.Width
	h := size.Height + parent.Height - parentContent.Height
	x, y = at.X-left, at.Y-top
	if workArea.Width > 0 && workArea.Height > 0 {
		x = max(min(x, workArea.X+workArea.Width-w), workArea.X)
		y = max(min(y, workArea.Y+workArea.Height-h), workArea.Y)
	}
	if x == 0 && y == 0 {
		y = 1
	}
	return x, y
}

// onWayland tells whether the app runs under a Wayland compositor, which
// places windows itself and does not tell where they are: GTK, which
// MyGo uses on Linux, takes Wayland when WAYLAND_DISPLAY is set, unless
// GDK_BACKEND puts another backend first.
func onWayland() bool {
	if runtime.GOOS != "linux" || os.Getenv("WAYLAND_DISPLAY") == "" {
		return false
	}
	first, _, _ := strings.Cut(os.Getenv("GDK_BACKEND"), ",")
	return first == "" || first == "wayland" || first == "*"
}

// WindowBounds tells where the window of kind is on the screen, in DIPs,
// as MyGo has them, while it shows.
func (p *platform) WindowBounds(kind app.WindowKind) (frame, content ui.Rect, ok bool) {
	var w *mygo.Window
	if kind == app.WindowMain {
		w = p.win
	} else if c := p.windows[kind]; c != nil {
		w = c.win
	}
	if w == nil || onWayland() || !w.IsVisible() || w.IsMinimized() {
		return ui.Rect{}, ui.Rect{}, false
	}
	return uiRect(w.Bounds()), uiRect(w.ContentBounds()), true
}

func uiRect(r mygo.Rectangle) ui.Rect {
	return ui.Rect{X: float32(r.X), Y: float32(r.Y), W: float32(r.Width), H: float32(r.Height)}
}

// WindowOrder is the windows open, the one focused last first: no system
// tells the app the order of its windows, and the window clicked last is
// the one on top.
func (p *platform) WindowOrder() []app.WindowKind { return slices.Clone(p.focused) }

// focus puts kind first in WindowOrder.
func (p *platform) focus(kind app.WindowKind) {
	p.focused = slices.DeleteFunc(p.focused, func(k app.WindowKind) bool { return k == kind })
	p.focused = slices.Insert(p.focused, 0, kind)
}

// cascadeOffset is how far down and right of its parent's corner a
// Cascade window opens, in DIPs: about a title bar's height.
const cascadeOffset = 30

func (p *platform) RetitleWindow(kind app.WindowKind) {
	if w := p.windows[kind]; w != nil {
		w.win.SetTitle(w.title())
	}
}

func (p *platform) FocusWindow(kind app.WindowKind) {
	if kind == app.WindowMain {
		p.raise() // out of the tray, or restored, too
		return
	}
	if w := p.windows[kind]; w != nil {
		bringToFront(w.win)
	}
}

// bringToFront makes w the key window, out of the taskbar or Dock first
// when it is minimized, as a top-level window can be.
func bringToFront(w interface {
	IsMinimized() bool
	Restore()
	Focus()
}) {
	if w.IsMinimized() {
		w.Restore()
	}
	w.Focus()
}

func (p *platform) CloseWindow(kind app.WindowKind) {
	if w := p.windows[kind]; w != nil {
		w.closing = true
		w.win.Close()
	}
}

// retitle sets the windows' titles again in the language shown now.
func (p *platform) retitle() {
	p.win.SetTitle(locales.AppTitle())
	for _, w := range p.windows {
		w.win.SetTitle(w.title())
	}
}

func (p *platform) OpenFiles(parent app.WindowKind, title string, folder bool) ([]string, error) {
	return mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: p.owner(parent), Title: title, Directory: folder, Multiple: !folder})
}

func (p *platform) ChooseFolder(parent app.WindowKind, title string) (string, error) {
	return p.openOne(parent, mygo.OpenDialogOptions{Title: title, Directory: true, CreateDirectories: true})
}

func (p *platform) OpenFile(parent app.WindowKind, title, dir string) (string, error) {
	return p.openOne(parent, mygo.OpenDialogOptions{Title: title, DefaultPath: dir, ShowHiddenFiles: true})
}

func (p *platform) OpenImage(parent app.WindowKind, title string) (string, error) {
	return p.openOne(parent, mygo.OpenDialogOptions{Title: title, Filters: []mygo.FileFilter{{
		Name:       locales.ImageFiles(),
		Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "bmp"},
	}}})
}

func (p *platform) OpenVSIX(parent app.WindowKind, title string) (string, error) {
	return p.openOne(parent, mygo.OpenDialogOptions{Title: title, Filters: []mygo.FileFilter{{
		Name:       locales.VsixFiles(),
		Extensions: []string{"vsix"},
	}}})
}

// OpenFolder shows hidden folders, as FinalShell's ~/.finalshell on Linux
// and ~/Library on macOS are.
func (p *platform) OpenFolder(parent app.WindowKind, title string) (string, error) {
	return p.openOne(parent, mygo.OpenDialogOptions{Title: title, Directory: true, ShowHiddenFiles: true})
}

// OpenFileOfType shows hidden files, as ~/.ssh/config is.
func (p *platform) OpenFileOfType(parent app.WindowKind, title, typeName string, extensions []string) (string, error) {
	opts := mygo.OpenDialogOptions{Title: title, ShowHiddenFiles: true}
	if len(extensions) > 0 {
		opts.Filters = []mygo.FileFilter{{Name: typeName, Extensions: extensions}}
	}
	return p.openOne(parent, opts)
}

// openOne asks for one file as opts say, over the window of parent, or
// the main window when that is not open: "" when canceled.
func (p *platform) openOne(parent app.WindowKind, opts mygo.OpenDialogOptions) (string, error) {
	opts.Parent = p.owner(parent)
	paths, err := mygo.Dialog.Open(opts)
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (p *platform) SaveFile(parent app.WindowKind, title, path, typeName string, extensions []string) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: p.owner(parent), Title: title, DefaultPath: path, CreateDirectories: true,
		Filters: []mygo.FileFilter{{Name: typeName, Extensions: extensions}},
	})
}

// owner is the window of parent, or the main window when that is not
// open, for a dialog over it. It is called off the UI thread.
func (p *platform) owner(parent app.WindowKind) *mygo.Window {
	// The windows are the UI thread's; the dialog waits on this one.
	owner := make(chan *mygo.Window, 1)
	p.win.Update(func() {
		w := p.win
		if c := p.windows[parent]; c != nil {
			w = c.win
		}
		owner <- w
	})
	return <-owner
}

func (p *platform) DownloadsDir() string {
	if dir, err := mygo.App.Path(mygo.PathDownloads); err == nil && dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Downloads")
}

func (p *platform) ShowInFolder(path string)   { mygo.Shell.ShowItemInFolder(path) }
func (p *platform) OpenPath(path string) error { return mygo.Shell.OpenPath(path) }
func (p *platform) SetLocale(tag string)       { mygo.App.SetLocale(tag) }
func (p *platform) Languages() []string        { return mygo.App.Languages() }

// SetAppearance makes every window light or dark, or follow the system.
func (p *platform) SetAppearance(a config.Appearance) { mygo.Theme.SetSource(themeSource(a)) }

// themeSource is the appearance a as MyGo names it.
func themeSource(a config.Appearance) mygo.ThemeSource {
	switch a.Normal() {
	case config.AppearanceLight:
		return mygo.ThemeLight
	case config.AppearanceDark:
		return mygo.ThemeDark
	}
	return mygo.ThemeSystem
}

// ShowTransfers puts the count on the Dock icon (macOS; the launcher
// entry on Linux docks that show one) and the progress under it, or on
// the taskbar button (Windows), where MyGo shows SetProgressBar.
func (p *platform) ShowTransfers(count int, progress float64) {
	mygo.App.SetBadgeCount(count)
	switch {
	case count == 0:
		p.win.SetProgressBar(mygo.ProgressBar{})
	case progress < 0:
		p.win.SetProgressBar(mygo.ProgressBar{State: mygo.ProgressIndeterminate})
	default:
		p.win.SetProgressBar(mygo.ProgressBar{State: mygo.ProgressNormal, Value: progress})
	}
}

// TempDir is in the app's cache folder: the copies of remote files
// opened with other apps, which the app clears out after a day.
func (p *platform) TempDir() string {
	dir, err := mygo.App.Path(mygo.PathCache)
	if err != nil || dir == "" {
		dir = filepath.Join(os.TempDir(), "finallyshell")
	}
	return filepath.Join(dir, "opened")
}

func (p *platform) WriteClipboardData(data transfer.Data) error {
	return mygo.Clipboard.Write(data)
}

// SetFullScreen and IsFullScreen put the main window of kind in the
// system's full screen, for the app's (internal/app/fullscreen.go).
func (p *platform) SetFullScreen(kind app.WindowKind, on bool) {
	if w := p.mainWindow(kind); w != nil {
		w.SetFullScreen(on)
	}
}

func (p *platform) IsFullScreen(kind app.WindowKind) bool {
	w := p.mainWindow(kind)
	return w != nil && w.IsFullScreen()
}

// mainWindow is the main window of kind, WindowMain the first: nil when
// it is not open.
func (p *platform) mainWindow(kind app.WindowKind) *mygo.Window {
	if kind == app.WindowMain {
		return p.win
	}
	if w := p.windows[kind]; w != nil {
		return w.win
	}
	return nil
}

func mainWindowOptions(workArea mygo.Rectangle) mygo.WindowOptions {
	opts := mygo.WindowOptions{Width: 1280, Height: 820, MinWidth: 900, MinHeight: 560}
	// MyGo centers the window on the primary work area on Windows. Leave one
	// DIP at the limit because fractional scaling can round the work area up.
	if workArea.Width > 0 {
		opts.Width = min(opts.Width, max(1, workArea.Width-1))
		opts.MinWidth = min(opts.MinWidth, opts.Width)
	}
	if workArea.Height > 0 {
		opts.Height = min(opts.Height, max(1, workArea.Height-1))
		opts.MinHeight = min(opts.MinHeight, opts.Height)
	}
	return opts
}

func main() {
	// `finallyshell mcp`: the stdio MCP server coding agents start, a
	// relay to the running app (internal/agent). It opens no window and
	// takes no single-instance lock, as the app it talks to holds it.
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		if err := agent.RelayStdio(agent.SocketPath(config.Dir())); err != nil {
			os.Exit(1)
		}
		return
	}
	// One instance at a time: launching the app again brings the running
	// one's window back, from the tray too (raise), and two instances never
	// write hosts.json and settings.json over each other. This runs before
	// anything else, as MyGo reads the launch's Wayland activation token
	// here, before GTK starts.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	app.CleanClipboardCopies()
	settings := config.LoadSettings()
	if lang := settings.Language; lang != "" {
		mygo.App.SetLocale(lang)
	}
	// Light, dark or the system's, native title bars included, from the
	// first frame.
	mygo.Theme.SetSource(themeSource(settings.Appearance))
	useUpdater() // updates.go
	mygo.App.WhenReady(func() {
		if runtime.GOOS == "darwin" {
			setAppMenu() // once the app knows its language
		}
		plat := &platform{windows: map[app.WindowKind]*childWindow{}}
		a := app.New(plat)
		a.NewTab() // it starts on the start page
		var workArea mygo.Rectangle
		if runtime.GOOS == "windows" {
			workArea = mygo.Screen.PrimaryDisplay().WorkArea
		}
		opts := mainWindowOptions(workArea)
		opts.Title = locales.AppTitle()
		opts.Content = ui.View(a.View)
		plat.win = mygo.NewWindow(opts)
		plat.focused = []app.WindowKind{app.WindowMain}
		plat.win.OnFocus(func() { plat.focus(app.WindowMain) })
		plat.win.OnLeaveFullScreen(a.WindowLeftFullScreen)
		// The close button may hide the window to the tray, or ask first;
		// a quit may ask too (closing.go in internal/app).
		plat.win.OnClose(func(e *mygo.CloseEvent) {
			if !a.CloseRequested() {
				e.PreventDefault()
			}
		})
		mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
			if !a.QuitRequested() {
				e.PreventDefault()
			}
		})
		// Its children close with it, before this runs; CloseAll closes
		// the top-level windows, which have no parent: the other main
		// windows, the file editor and the panels' windows.
		plat.win.OnClosed(func() {
			if plat.tray != nil {
				plat.tray.Destroy()
				plat.tray = nil
			}
			a.CloseAll()
		})
		// The Dock icon (macOS) shows the window hidden in the tray, also
		// while another window is visible: the file editor stays open
		// with unsaved changes when the main window hides. showMain does
		// nothing when the window is not in the tray.
		mygo.App.OnActivate(func(bool) { plat.showMain() })
		mygo.App.OnSecondInstance(func([]string, string) { plat.raise() })
		mygo.App.OnLocaleChanged(func(string) {
			plat.retitle()
			if runtime.GOOS == "darwin" {
				setAppMenu() // its Check for Updates… in the new language
			}
		})
		plat.watchUpdates()
		a.StartMCP() // when Options › MCP allows agents
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
