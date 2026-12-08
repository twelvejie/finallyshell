package app

import (
	"errors"
	"strconv"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// WindowKeys is the key manager: the private keys imported into the
// system's credential store, which connections choose by name. It is
// modal to the connection manager, as the import window is.
const WindowKeys WindowKind = "keys"

var keysSpec = WindowSpec{
	Kind:  WindowKeys,
	Title: locales.KeyManagerTitle,
	Width: 680, Height: 470,
	MinWidth: 560, MinHeight: 400,
	Parent: WindowManager,
	Modal:  true,
}

// keyManagerState is the key manager window's.
type keyManagerState struct {
	list ui.ListState
	row  int    // the row chosen in the list, -1 for none
	sel  string // the ID of the key chosen
	// question asks before deleting the key chosen.
	question *keyQuestion
	// busy is set while a delete waits for the credential store.
	busy bool
	// err says why the last delete failed, in the language shown.
	err func() string
	// dlg is the Import or Edit dialog's state, while it is open
	// (keyimport.go).
	dlg *keyDialog
}

// keyQuestion asks before deleting key, naming the hosts that use it.
type keyQuestion struct {
	key   *config.SSHKey
	users []*config.Host
}

// openKeyManager opens the key manager over the connection manager, or
// brings it to the front.
func (a *App) openKeyManager() {
	if a.windowOpen(WindowKeys) {
		a.plat.FocusWindow(WindowKeys)
		return
	}
	k := &a.keyUI
	k.row, k.question, k.err, k.busy = -1, nil, nil, false
	if a.keys.Key(k.sel) == nil {
		k.sel = ""
	}
	a.checkSecrets() // to say, before Import…, that there is no store
	a.openWindow(keysSpec, a.keyManagerView)
}

func keyColumns() []ui.TableColumn {
	return []ui.TableColumn{
		{ID: "name", Title: locales.KeyColName(), MinWidth: 140},
		{ID: "type", Title: locales.KeyColType(), Width: 110},
		{ID: "bits", Title: locales.KeyColBits(), Width: 80, Align: ui.End},
	}
}

// keyBits is a key's length as the list shows it.
func keyBits(k *config.SSHKey) string {
	if k.Bits == 0 {
		return "–"
	}
	return strconv.Itoa(k.Bits)
}

// keyManagerView is the key manager's window: the list of keys with
// Import…, Edit and Delete beside it, the chosen key's details under it,
// and where the keys are kept, with Close, at the bottom.
func (a *App) keyManagerView(c *ui.Context) {
	k := &a.keyUI
	keys := a.keys.Sorted()
	k.row = -1
	for i, key := range keys {
		if key.ID == k.sel {
			k.row = i
		}
	}
	var chosen *config.SSHKey
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Grow(1).MinHeight(0).Gap(12).Padding(14, 16, 10, 16).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(8).Children(func() {
				k.list.Selected = &k.row
				k.list.Label = func(i int) string { return keys[i].Name }
				table := ui.Table(c, &k.list, keyColumns(), len(keys), func(row, col int) {
					key := keys[row]
					switch col {
					case 0:
						ui.Text(c, key.Name).SingleLine().MinWidth(0)
					case 1:
						ui.Text(c, key.Type).SingleLine()
					case 2:
						ui.Spacer(c)
						ui.Text(c, keyBits(key)).SingleLine()
					}
				}).Grow(1).MinHeight(0).Border(1, theme.Border).Radius(4)
				table.Children(func() {
					if len(keys) == 0 {
						ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
							widgets.Muted(c, locales.KeysEmpty()).TextAlign(ui.Center).Padding(12)
						})
					}
				})
				if k.row >= 0 && k.row < len(keys) {
					k.sel, chosen = keys[k.row].ID, keys[k.row]
				}
				if table.Submitted() && chosen != nil {
					a.openKeyDialog(chosen)
				}
				a.keyDetail(c, chosen)
			})
			ui.Column(c).Gap(8).Width(110).Shrink(0).AlignSelf(ui.Start).Children(func() {
				noStore := a.secretsUnavailable()
				if ui.Button(c, locales.KeyImportButton()).Disabled(noStore || k.busy).Clicked() {
					a.openKeyDialog(nil)
				}
				if ui.Button(c, locales.Edit()).Disabled(chosen == nil || k.busy).Clicked() && chosen != nil {
					a.openKeyDialog(chosen)
				}
				if ui.Button(c, locales.Delete()).Disabled(chosen == nil || k.busy).Clicked() && chosen != nil {
					k.question = &keyQuestion{key: chosen, users: a.keyUsers(chosen)}
				}
				if k.busy {
					ui.Spinner(c).AlignSelf(ui.Center)
				}
			})
		})
		ui.Row(c).Gap(12).Padding(10, 16).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(theme.Border).Children(func() {
			switch {
			case k.err != nil:
				ui.Text(c, k.err()).TextColor(theme.Danger).Grow(1).MinWidth(0)
			case a.secretsUnavailable():
				ui.Text(c, locales.KeysNoStore(storeName())).TextColor(theme.Danger).FontSize(12).Grow(1).MinWidth(0)
			default:
				widgets.Muted(c, locales.KeysStoredNote(storeName())).FontSize(12).Grow(1).MinWidth(0)
			}
			if ui.Button(c, locales.Close()).Clicked() {
				a.closeWindow(WindowKeys)
			}
		})
	})
	a.keyQuestionView(c)
}

// keyDetail is the line under the list for the key chosen: its
// fingerprint, whether it has a passphrase, how many hosts use it.
func (a *App) keyDetail(c *ui.Context, key *config.SSHKey) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).MinHeight(20).Children(func() {
		if key == nil {
			return
		}
		muted := theme.TextMuted
		ui.Text(c, shortFingerprint(key.Fingerprint)).Font(monoFamily).FontSize(12).TextColor(muted).SingleLine().
			Tooltip(key.Fingerprint)
		dot := func() { ui.Text(c, "·").TextColor(muted) }
		dot()
		if key.Encrypted {
			ui.Icon(c, icons.Get("lock")).FontSize(12).TextColor(muted)
			ui.Text(c, locales.KeyHasPassphrase()).FontSize(12).TextColor(muted).SingleLine()
		} else {
			ui.Text(c, locales.KeyNoPassphrase()).FontSize(12).TextColor(muted).SingleLine()
		}
		dot()
		ui.Text(c, locales.KeyUsedBy(len(a.keyUsers(key)))).FontSize(12).TextColor(muted).SingleLine().MinWidth(0)
	})
}

// monoFamily is the font of fingerprints and host names in lists.
const monoFamily = config.DefaultTermFontFamily

// keyQuestionView asks before deleting a key, naming the hosts that use
// it, which cannot log in without it.
func (a *App) keyQuestionView(c *ui.Context) {
	k := &a.keyUI
	q := k.question
	if q == nil {
		return
	}
	open := true
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(420).Gap(12).Children(func() {
			ui.Text(c, locales.DeleteKeyTitle(q.key.Name)).FontSize(15).Bold()
			if len(q.users) > 0 {
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, locales.DeleteKeyInUse(len(q.users)))
					var names []string
					for _, h := range q.users {
						names = append(names, h.Title())
					}
					ui.Text(c, strings.Join(names, locales.ListSeparator())).Font(monoFamily).FontSize(12)
				})
			}
			widgets.Muted(c, locales.DeleteKeyBody(storeName()))
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, locales.Cancel()).Clicked() {
					open = false
				}
				if ui.PrimaryButton(c, locales.Delete()).Clicked() {
					open = false
					a.deleteKey(q.key)
				}
			})
		})
	})
	if !open && k.question == q {
		k.question = nil
	}
}

// deleteKey deletes key from the credential store, then from keys.json.
// The hosts that use it keep their reference, and show that this device
// does not have the key, until one with its fingerprint is imported.
func (a *App) deleteKey(key *config.SSHKey) {
	k := &a.keyUI
	k.busy, k.err = true, nil
	a.deleteKeySecret(key.ID, func(err error) {
		k.busy = false
		// Without a store there is nothing to delete there.
		if err != nil && !errors.Is(err, errors.ErrUnsupported) {
			k.err = func() string { return locales.ErrDeleteKey(err.Error()) }
			return
		}
		before := a.keys.Clone()
		a.keys.Remove(key.ID)
		if err := a.saveKeyRing(); err != nil {
			a.keys = before
			k.err = func() string { return locales.ErrSaveFailed(err.Error()) }
			return
		}
		if k.sel == key.ID {
			k.sel = ""
		}
		a.redraw() // the editor's select shows the key missing
	})
}

// keyChoices are the keys a select offers, by name.
func (a *App) keyChoices() []*config.SSHKey { return a.keys.Sorted() }

// uniqueKeyName is base, or base with a number after it, that no key
// but the one with the ID except has.
func (a *App) uniqueKeyName(base, except string) string {
	taken := func(name string) bool {
		k := a.keys.ByName(name)
		return k != nil && k.ID != except
	}
	name := base
	for n := 2; taken(name); n++ {
		name = base + "-" + strconv.Itoa(n)
	}
	return name
}
