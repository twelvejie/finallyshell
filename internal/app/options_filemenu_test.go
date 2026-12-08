package app

import (
	"path"
	"slices"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/locales"
	"github.com/egoist/mygo/ui"
)

func TestResolveSFTPMenuOrder(t *testing.T) {
	// Simulate a configuration saved before downloadTo was available.
	var saved []string
	for _, id := range defaultFileMenuOrder {
		if id != "downloadTo" {
			saved = append(saved, id)
		}
	}
	saved = append([]string{"copyPath", "future", "-"}, saved...)
	got := resolveFileMenuOrder(config.NewNames(saved...))
	download := slices.Index(got, "download")
	if !slices.Equal(got[:3], []string{"copyPath", "future", "-"}) ||
		download < 0 || got[download+1] != "downloadTo" ||
		slices.Index(got[1:], "copyPath") >= 0 {
		t.Fatalf("resolved order %q", got)
	}
}

func TestSFTPMenuCustomization(t *testing.T) {
	f := newEditorFixture(t)
	a, tt := f.a, f.tt
	a.openOptions()
	options := f.p.show(t, WindowOptions)
	if err := options.Click(locales.OptionsSftpMenus()); err != nil {
		t.Fatal(err)
	}
	if err := options.Click(locales.Download()); err != nil {
		t.Fatal(err)
	}
	options.Key(ui.Shift, ui.KeyF10)
	if err := options.ChooseMenuItem(locales.SftpMenuMoveDown()); err != nil {
		t.Fatalf("open the focused row's menu from the keyboard: %v", err)
	}
	orderAfterKey := config.LoadSettings().SFTPMenuOrder.List()
	if slices.Index(orderAfterKey, "download") != slices.Index(orderAfterKey, "downloadTo")+1 {
		t.Fatalf("order after Move down %q", orderAfterKey)
	}
	from, ok := options.Find(locales.DownloadTo())
	if !ok {
		t.Fatal("Download To is missing from the settings page")
	}
	to, ok := options.Find(locales.Edit())
	if !ok {
		t.Fatal("Edit is missing from the settings page")
	}
	options.Press(from.X+from.W/2, from.Y+from.H/2)
	options.Move(from.X+from.W/2, from.Y+from.H/2)
	options.Move(to.X+to.W/2, to.Y+1)
	options.Release(to.X+to.W/2, to.Y+1)
	options.Frame()
	saved := config.LoadSettings()
	order := saved.SFTPMenuOrder.List()
	if !saved.SFTPMenuHidden.Has("download") ||
		slices.Index(order, "downloadTo") < 0 ||
		slices.Index(order, "downloadTo") >= slices.Index(order, "edit") {
		t.Fatalf("saved order %q, hidden %q", order, saved.SFTPMenuHidden.List())
	}

	if err := options.Click(locales.SftpMenuAddSeparator()); err != nil {
		t.Fatal(err)
	}
	if order := config.LoadSettings().SFTPMenuOrder.List(); len(order) == 0 || order[len(order)-1] != "-" {
		t.Fatalf("separator was not saved: %q", order)
	}

	menu := tableMenu(t, tt, "app.yaml")
	if len(menu) == 0 || menu[0] != locales.DownloadTo() || slices.Contains(menu, locales.Download()) {
		t.Fatalf("custom table menu %q", menu)
	}
	for i, item := range menu {
		if item == "-" && (i == 0 || i == len(menu)-1 || menu[i-1] == "-") {
			t.Fatalf("stray separator in %q", menu)
		}
	}

	tt.CloseMenu()
	button, ok := tt.AccessByRole(ui.RoleButton, locales.Download())
	if !ok {
		t.Fatal("download toolbar button is missing")
	}
	r := button.Bounds
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	if !slices.Contains(tt.Menu(), locales.Download()) {
		t.Fatalf("download toolbar menu %q", tt.Menu())
	}
	tt.CloseMenu()

	if err := options.Click(locales.LayoutRestoreDefaults()); err != nil {
		t.Fatal(err)
	}
	if s := config.LoadSettings(); s.SFTPMenuOrder != "" || s.SFTPMenuHidden != "" {
		t.Fatalf("settings after reset: %q, %q", s.SFTPMenuOrder, s.SFTPMenuHidden)
	}
	if menu := tableMenu(t, tt, "app.yaml"); len(menu) == 0 || menu[0] != locales.Edit() {
		t.Fatalf("reset table menu %q", menu)
	}
}

func TestSFTPMenuSharedVisibilityAndCopyTarget(t *testing.T) {
	f := newEditorFixture(t)
	a, tt := f.a, f.tt
	a.settings.SFTPMenuOrder = config.NewNames(append([]string{"copyPath"}, defaultFileMenuOrder...)...)
	a.settings.SFTPMenuHidden = config.NewNames("newFolder", "newFile")
	menu := tableMenu(t, tt, "app.yaml")
	if len(menu) == 0 || menu[0] != locales.CopyPath() ||
		slices.Contains(menu, locales.NewFolder()) || slices.Contains(menu, locales.NewFile()) {
		t.Fatalf("file table menu %q", menu)
	}
	tt.CloseMenu()
	f.menu(t, "deploy.sh", locales.CopyPath())
	if got := tt.Clipboard(); got != path.Join(f.dir, "deploy.sh") {
		t.Fatalf("copied %q", got)
	}
	f.showInTree(t, "/")
	tt.RightClickAt(treeRowCenter(t, tt, "/"))
	menu = tt.Menu()
	if len(menu) == 0 || menu[0] != locales.CopyPath() ||
		slices.Contains(menu, locales.NewFolder()) || slices.Contains(menu, locales.NewFile()) {
		t.Fatalf("folder tree menu %q", menu)
	}
	if err := tt.ChooseMenuItem(locales.CopyPath()); err != nil || tt.Clipboard() != "/" {
		t.Fatalf("copy root: %v, clipboard %q", err, tt.Clipboard())
	}
}
