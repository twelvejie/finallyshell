package app

// The connection editor's "Key" select, for a host that logs in with a
// private key: the keys of the key manager by name and, last, "Key
// file", which shows the key file's row and its passphrase as before.

import (
	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// keyChoice is what the editor's Key select holds: a key of the key
// manager, a key file, or the host's key that this device does not have.
type keyChoice struct {
	id      string // the key chosen, by its ID here; "" for none
	missing bool   // the host's key, which this device does not have
	// fingerprint is the key's, of the one chosen or the one missing.
	fingerprint string
	// refID is the key's ID as the host saved it, which may be another
	// device's: saving keeps it while the choice is the host's own key.
	refID string
}

// file says the choice is the key file.
func (k keyChoice) file() bool { return k.id == "" && !k.missing }

// The select's values that are not keys.
const (
	keyValueFile    = "\x00file"
	keyValueMissing = "\x00missing"
)

// keyChoiceOf is the choice of h, a saved host that logs in with a key.
func (a *App) keyChoiceOf(h *config.Host) keyChoice {
	if !h.UsesManagedKey() {
		return keyChoice{}
	}
	ch := keyChoice{refID: h.KeyID, fingerprint: h.KeyFingerprint}
	if k := a.keys.Resolve(h); k != nil {
		ch.id, ch.fingerprint = k.ID, k.Fingerprint
	} else {
		ch.missing = true
	}
	return ch
}

// defaultKeyChoice is the choice of a host that did not log in with a
// key: the first key by name, the key file when there is none.
func (a *App) defaultKeyChoice() keyChoice {
	if keys := a.keys.Sorted(); len(keys) > 0 {
		return keyChoice{id: keys[0].ID, fingerprint: keys[0].Fingerprint}
	}
	return keyChoice{}
}

// refreshKeyChoice follows the key manager while the editor is open: a
// key chosen that was deleted is missing, and one missing that was
// imported, as one with its fingerprint, is chosen again.
func (a *App) refreshKeyChoice(ed *connEditor) {
	ch := &ed.key
	switch {
	case ch.id != "" && a.keys.Key(ch.id) == nil:
		ch.id, ch.missing = "", true
	case ch.missing:
		if k := a.keys.ByFingerprint(ch.fingerprint); k != nil {
			ch.id, ch.missing = k.ID, false
		} else if k := a.keys.Key(ch.refID); k != nil {
			ch.id, ch.missing, ch.fingerprint = k.ID, false, k.Fingerprint
		}
	}
}

// saveKeyChoice saves the editor's key into h, which it saves: the key's
// ID and fingerprint, none for a key file or another way to log in. The
// host's own key, chosen as it was, keeps the reference it had, which
// may be another device's ID; so does a key this computer does not have.
func (a *App) saveKeyChoice(h *config.Host, ed *connEditor) {
	if h.Auth != config.AuthKey || ed.key.file() {
		h.KeyID, h.KeyFingerprint = "", ""
		return
	}
	k := a.keys.Key(ed.key.id)
	if k == nil || h.UsesManagedKey() && a.keys.Resolve(h) == k {
		return
	}
	h.KeyID, h.KeyFingerprint = k.ID, k.Fingerprint
}

// keySelectField is the Key row: the select, and what it means. A key
// this computer does not have is a warning, not an error that keeps OK
// from saving: on a device the host was synced to, the rest of the host
// can still be edited, and saving keeps its reference (saveKeyChoice).
func (a *App) keySelectField(c *ui.Context, ed *connEditor) {
	a.refreshKeyChoice(ed)
	f := ui.Field(c, locales.FieldKey(), func() { a.keySelect(c, ed) })
	switch {
	case ed.key.missing:
		f.Error(locales.ErrKeyNotHereEditor(shortFingerprint(ed.key.fingerprint)))
	case !ed.key.file():
		f.Description(locales.KeyPassphraseSaved())
	}
}

// keySelect is the select of the keys by name, then "Key file".
func (a *App) keySelect(c *ui.Context, ed *connEditor) {
	keys := a.keyChoices()
	cur := ed.key.id
	switch {
	case ed.key.missing:
		cur = keyValueMissing
	case cur == "":
		cur = keyValueFile
	}
	sel := ui.SelectBase(c, &cur)
	border := theme.Border
	if ed.key.missing {
		border = theme.Danger
	}
	trig := sel.Trigger.Label(locales.FieldKey()).Width(300).Padding(theme.Space(1.5), theme.Space(2.5)).Gap(theme.Space(1.5)).
		Radius(theme.Radius).Background(theme.Surface).Border(1, border).AlignItems(ui.Center)
	chosen := a.keys.Key(ed.key.id)
	trig.Children(func() {
		switch {
		case ed.key.missing:
			ui.Icon(c, icons.Get("triangle-alert")).FontSize(13).TextColor(theme.Danger)
			ui.Text(c, locales.KeyNotFound()).TextColor(theme.Danger).SingleLine().MinWidth(0)
		case chosen != nil:
			ui.Text(c, chosen.Name).SingleLine().MinWidth(0).Shrink(1)
			ui.Text(c, chosen.Type).FontSize(12).TextColor(theme.TextMuted).SingleLine().Shrink(0)
		default:
			ui.Text(c, locales.KeyFileChoice()).SingleLine().MinWidth(0)
		}
		ui.Spacer(c)
		ui.Icon(c, icons.Get("chevron-down")).FontSize(13).TextColor(theme.TextMuted)
	})
	sel.Popup(func(panel ui.Element) {
		panel.Margin(theme.Space(1), 0, 0, 0).Padding(theme.Space(1)).Radius(theme.Radius+2).Background(theme.Background).
			Border(1, theme.Border).Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.18)).Width(300)
		item := func(value string, fill func(fg, muted ui.Color)) {
			it := sel.Item(value).Padding(theme.Space(1.5), theme.Space(2.5)).Radius(theme.Radius).Gap(8).AlignItems(ui.Center)
			fg, muted := theme.Text, theme.TextMuted
			switch {
			case it.Highlighted():
				it.Background(theme.Accent)
				fg, muted = theme.AccentText, theme.AccentText.Alpha(0.8)
			case value == cur:
				it.Background(theme.Surface)
			}
			it.Children(func() { fill(fg, muted) })
		}
		for _, k := range keys {
			item(k.ID, func(fg, muted ui.Color) {
				ui.Text(c, k.Name).TextColor(fg).SingleLine().MinWidth(0).Shrink(1)
				ui.Spacer(c)
				ui.Text(c, k.Type+" "+keyBits(k)).FontSize(12).TextColor(muted).SingleLine().Shrink(0)
			})
		}
		if len(keys) > 0 {
			ui.Divider(c).Margin(theme.Space(1), theme.Space(2))
		}
		item(keyValueFile, func(fg, _ ui.Color) {
			ui.Text(c, locales.KeyFileChoice()).TextColor(fg).SingleLine()
		})
	})
	if !trig.Changed() {
		return
	}
	switch k := a.keys.Key(cur); {
	case cur == keyValueFile:
		ed.key.id, ed.key.missing = "", false
	case k != nil:
		ed.key.id, ed.key.missing, ed.key.fingerprint = k.ID, false, k.Fingerprint
	}
}
