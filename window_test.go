package main

import (
	"slices"
	"testing"

	"finallyshell/internal/app"

	"github.com/egoist/mygo"
)

// A dialog is owned by its parent and cannot be minimized; a top-level
// window, as the file editor's, has no owner, is not modal and can be
// minimized. Both open centered over the parent.
func TestSecondaryWindowOptions(t *testing.T) {
	parent := new(mygo.Window)
	bounds := mygo.Rectangle{X: 100, Y: 200, Width: 1280, Height: 820}
	spec := app.WindowSpec{Title: func() string { return "Editor" }, Width: 1000, Height: 700}
	owned := secondaryWindowOptions(spec, parent, bounds)
	if owned.Parent != parent || !owned.DisableMinimize || owned.Modal || owned.AlwaysOnTop {
		t.Fatalf("owned window options %+v", owned)
	}
	spec.TopLevel = true
	top := secondaryWindowOptions(spec, parent, bounds)
	if top.Parent != nil || top.DisableMinimize || top.Modal || top.AlwaysOnTop || top.Panel {
		t.Fatalf("top-level window options %+v", top)
	}
	if top.X != 240 || top.Y != 260 || top.X != owned.X || top.Y != owned.Y {
		t.Errorf("owned position (%d, %d), top-level position (%d, %d)", owned.X, owned.Y, top.X, top.Y)
	}
	if top.Title != "Editor" || top.Width != 1000 || top.Height != 700 || !top.UseContentSize {
		t.Errorf("top-level window options %+v", top)
	}
	spec.TopLevel, spec.Modal = false, true
	modal := secondaryWindowOptions(spec, parent, bounds)
	if modal.Parent != parent || !modal.Modal || !modal.DisableMinimize {
		t.Errorf("modal dialog options %+v", modal)
	}
}

// fakeFront records what bringToFront does to a window.
type fakeFront struct {
	minimized bool
	calls     []string
}

func (w *fakeFront) IsMinimized() bool { return w.minimized }
func (w *fakeFront) Restore()          { w.minimized = false; w.calls = append(w.calls, "restore") }
func (w *fakeFront) Focus()            { w.calls = append(w.calls, "focus") }

// Opening a file again focuses the editor's window, which is restored
// first when it is minimized.
func TestBringToFront(t *testing.T) {
	w := &fakeFront{minimized: true}
	bringToFront(w)
	if w.minimized || !slices.Equal(w.calls, []string{"restore", "focus"}) {
		t.Errorf("minimized: %v, still minimized %v", w.calls, w.minimized)
	}
	w = &fakeFront{}
	bringToFront(w)
	if !slices.Equal(w.calls, []string{"focus"}) {
		t.Errorf("shown: %v", w.calls)
	}
}
