package app

import (
	"crypto/x509"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"finallyshell/internal/config"
	"finallyshell/internal/icons"
	"finallyshell/internal/keystore"
	"finallyshell/internal/sshx"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// WindowKeyDialog is the key manager's Import and Edit dialog, modal to
// the key manager.
const WindowKeyDialog WindowKind = "keydialog"

// keyDialogSpec is how the dialog opens: Import key, or Edit key.
func keyDialogSpec(edit bool) WindowSpec {
	title := locales.ImportKeyTitle
	if edit {
		title = locales.EditKeyTitle
	}
	return WindowSpec{
		Kind:  WindowKeyDialog,
		Title: title,
		Width: 560, Height: 430,
		MinWidth: 480, MinHeight: 400,
		Parent: WindowKeys,
		Modal:  true,
	}
}

// maxKeyFile is the largest file read as a private key: far more than
// any key, so that choosing a large file by mistake reads little.
const maxKeyFile = 64 << 10

// errKeyFileTooLarge is a file over maxKeyFile.
var errKeyFileTooLarge = errors.New("the file is too large to be a private key")

// keyDialog is the Import or Edit dialog's state.
type keyDialog struct {
	edit *config.SSHKey // the key edited; nil to import one

	// path is the file typed or chosen; read is the path whose content
	// data holds, and readErr why it could not be read. info is what
	// the key tells without its passphrase, and infoErr what is wrong
	// with it, sshx.ErrNeedPassphrase for none but a passphrase.
	path, read string
	reading    bool
	data       []byte
	readErr    error
	info       sshx.KeyInfo
	infoErr    error

	name     string
	autoName string // the name filled in from the file, until the user types another
	pass     string
	passErr  error  // the passphrase did not open the key
	passFor  string // the passphrase passErr is of

	checked bool          // Import was pressed: the errors show
	busy    bool          // checking the passphrase, or writing the store
	saveErr func() string // why saving failed
}

// wipe zeroes the key file's content the dialog read.
func (d *keyDialog) wipe() {
	clear(d.data)
	d.data = nil
}

// openKeyDialog opens the dialog to import a key, or with key to edit it.
func (a *App) openKeyDialog(key *config.SSHKey) {
	if a.windowOpen(WindowKeyDialog) {
		a.plat.FocusWindow(WindowKeyDialog)
		return
	}
	d := &keyDialog{edit: key}
	if key != nil {
		d.name = key.Name
	}
	a.keyUI.dlg = d
	spec := keyDialogSpec(key != nil)
	spec.Closed = func() {
		d.wipe()
		if a.keyUI.dlg == d {
			a.keyUI.dlg = nil
		}
	}
	a.openWindow(spec, a.keyDialogView)
}

// readKeyFile reads the file of d.path on a goroutine, once it changed,
// and tells what key it holds.
func (a *App) readKeyFile(d *keyDialog) {
	path := strings.TrimSpace(d.path)
	if path == d.read {
		return
	}
	d.read, d.readErr, d.info, d.infoErr, d.passErr = path, nil, sshx.KeyInfo{}, nil, nil
	d.wipe()
	if path == "" {
		return
	}
	d.reading = true
	go func() {
		data, err := readSmallFile(sshx.ExpandHome(path))
		var info sshx.KeyInfo
		var infoErr error
		if err == nil {
			info, infoErr = sshx.InspectKey(data, "")
		}
		a.post(func() {
			if a.keyUI.dlg != d || d.read != path {
				clear(data)
				return
			}
			d.reading = false
			d.data, d.readErr, d.info, d.infoErr = data, err, info, infoErr
			if err == nil && (infoErr == nil || errors.Is(infoErr, sshx.ErrNeedPassphrase)) && d.edit == nil && (d.name == "" || d.name == d.autoName) {
				d.name = a.uniqueKeyName(keyNameOf(path), "")
				d.autoName = d.name
			}
		})
	}()
}

// readSmallFile reads a file of at most maxKeyFile bytes.
func readSmallFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxKeyFile+1))
	if err != nil {
		clear(data)
		return nil, err
	}
	if len(data) > maxKeyFile {
		clear(data)
		return nil, errKeyFileTooLarge
	}
	return data, nil
}

// keyNameOf is the name a key file suggests: its name without .pem,
// .key or .ppk.
func keyNameOf(path string) string {
	name := filepath.Base(strings.ReplaceAll(path, `\`, "/"))
	for _, ext := range []string{".pem", ".key", ".ppk", ".PEM", ".KEY"} {
		name = strings.TrimSuffix(name, ext)
	}
	if name == "" || name == "." || name == "/" {
		return "key"
	}
	return name
}

// keyDialogProblems are what is wrong with the dialog's fields, by field:
// "file", "name", "pass". Some show before Import is pressed: what is
// wrong with the file chosen, a name taken, a wrong passphrase.
func (a *App) keyDialogProblems(d *keyDialog) map[string]string {
	errs := map[string]string{}
	path := strings.TrimSpace(d.path)
	editID := ""
	if d.edit != nil {
		editID = d.edit.ID
	}
	switch {
	case path == "":
		if d.checked && d.edit == nil {
			errs["file"] = locales.ErrKeyFileRequired()
		}
	case d.reading || d.read != path:
	case d.readErr != nil:
		if errors.Is(d.readErr, errKeyFileTooLarge) {
			errs["file"] = locales.ErrKeyNotPrivate()
		} else {
			errs["file"] = locales.ErrReadKey(keyFileErrorText(d.readErr))
		}
	case errors.Is(d.infoErr, sshx.ErrPublicKey):
		errs["file"] = locales.ErrKeyIsPublic()
	case d.infoErr != nil && !errors.Is(d.infoErr, sshx.ErrNeedPassphrase):
		errs["file"] = locales.ErrKeyNotPrivate()
	default:
		if k := a.keys.ByFingerprint(d.info.Fingerprint); k != nil && k.ID != editID {
			errs["file"] = locales.ErrKeyDuplicate(k.Name)
		}
		if d.info.Encrypted {
			switch {
			case d.passErr != nil && d.passFor == d.pass:
				errs["pass"] = locales.ErrWrongPassphrase()
			case d.checked && d.pass == "":
				errs["pass"] = locales.ErrKeyPassphraseRequired()
			}
		}
	}
	name := strings.TrimSpace(d.name)
	switch k := a.keys.ByName(name); {
	case name == "":
		if d.checked {
			errs["name"] = locales.ErrKeyNameRequired()
		}
	case k != nil && k.ID != editID:
		errs["name"] = locales.ErrKeyNameTaken(name)
	}
	return errs
}

// keyFileErrorText is what an error reading a file says, without the path,
// which the field shows.
func keyFileErrorText(err error) string {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// submitKeyDialog checks the fields, then the passphrase, on a goroutine,
// as a key's KDF takes a while, then writes the key to the credential
// store and keys.json, closing the dialog. Errors keep it open.
func (a *App) submitKeyDialog(d *keyDialog) {
	if d.busy {
		return
	}
	d.checked, d.saveErr = true, nil
	if len(a.keyDialogProblems(d)) > 0 || d.reading {
		return
	}
	name := strings.TrimSpace(d.name)
	if d.edit != nil && strings.TrimSpace(d.path) == "" {
		a.renameManagedKey(d, name)
		return
	}
	data := append([]byte(nil), d.data...)
	pass := ""
	if d.info.Encrypted {
		pass = d.pass
	}
	d.busy = true
	go func() {
		info, err := sshx.InspectKey(data, pass)
		a.post(func() {
			if a.keyUI.dlg != d {
				clear(data)
				return
			}
			if err != nil {
				d.busy = false
				clear(data)
				if errors.Is(err, x509.IncorrectPasswordError) || errors.Is(err, sshx.ErrNeedPassphrase) {
					d.passErr, d.passFor = err, pass
				} else {
					d.infoErr = err
				}
				return
			}
			d.info = info
			editID := ""
			if d.edit != nil {
				editID = d.edit.ID
			}
			if k := a.keys.ByFingerprint(info.Fingerprint); k != nil && k.ID != editID {
				d.busy = false
				clear(data)
				return // the file's error says so
			}
			a.storeKeyFromDialog(d, name, info, keystore.Secret{Key: data, Passphrase: pass})
		})
	}()
}

// storeKeyFromDialog writes the key checked into the store, as a new key
// or over the one edited, then keys.json, and, for one edited, the
// fingerprint of the hosts that use it, in hosts.json. A failure leaves
// the store and keys.json as they were: a new key is deleted from the
// store, an edited one gets its old content back. The operation goes on
// whether or not d is still open; only the dialog that started it is
// changed or closed, and errors with it closed show in the key manager.
func (a *App) storeKeyFromDialog(d *keyDialog, name string, info sshx.KeyInfo, s keystore.Secret) {
	id := config.NewKeyID()
	if d.edit != nil {
		id = d.edit.ID
	}
	open := func() bool { return a.keyUI.dlg == d }
	fail := func(msg func() string) {
		if open() {
			d.saveErr = msg
		} else {
			a.keyUI.err = msg
		}
		a.redraw()
	}
	a.replaceKeySecret(id, s, d.edit != nil, func(old *keystore.Secret, err error) {
		if open() {
			d.busy = false
		}
		if err != nil {
			fail(func() string { return locales.ErrStoreKey(storeName(), err.Error()) })
			return
		}
		var users []*config.Host
		k := a.keys.Key(id)
		var was config.SSHKey
		if k == nil {
			k = &config.SSHKey{ID: id, CreatedAt: time.Now()}
			a.keys.Keys = append(a.keys.Keys, k)
		} else {
			was = *k
			users = a.keyUsers(k)
		}
		k.Name, k.Type, k.Bits, k.Fingerprint, k.Encrypted = name, info.Type, info.Bits, info.Fingerprint, info.Encrypted
		if err := a.saveKeyRing(); err != nil {
			// keys.json as it was, and the store with it.
			if was.ID == "" {
				a.keys.Remove(id)
				a.deleteKeySecret(id, func(error) {})
				fail(func() string { return locales.ErrSaveFailed(err.Error()) })
				return
			}
			*k = was
			a.restoreKeySecret(id, old, func(rerr error) {
				if rerr != nil {
					fail(func() string { return locales.ErrKeyRollback(err.Error(), rerr.Error()) })
					return
				}
				fail(func() string { return locales.ErrSaveFailed(err.Error()) })
			})
			return
		}
		if old != nil {
			old.Wipe()
		}
		a.keyUI.sel = id
		// The hosts that use the key replaced follow it: by its ID here,
		// by its new fingerprint on the devices they sync to. As the
		// editor does, a failed save keeps them changed in memory and
		// says so, keeping the dialog open; Save again saves them.
		if len(users) > 0 {
			for _, h := range users {
				h.KeyID, h.KeyFingerprint = k.ID, k.Fingerprint
			}
			if err := a.saveHosts(a.hosts); err != nil {
				fail(func() string { return locales.ErrSaveFailed(err.Error()) })
				return
			}
		}
		if open() {
			a.closeWindow(WindowKeyDialog)
		}
		a.redraw()
	})
}

// renameManagedKey saves the name of the key edited, without new content.
func (a *App) renameManagedKey(d *keyDialog, name string) {
	k := a.keys.Key(d.edit.ID)
	if k == nil {
		d.saveErr = locales.ErrKeyGone
		return
	}
	old := k.Name
	k.Name = name
	if err := a.saveKeyRing(); err != nil {
		k.Name = old
		d.saveErr = func() string { return locales.ErrSaveFailed(err.Error()) }
		return
	}
	a.closeWindow(WindowKeyDialog)
	a.redraw()
}

// browseKeyFile asks for the private key file of the dialog, starting
// where the one typed is, else in ~/.ssh.
func (a *App) browseKeyFile(d *keyDialog) {
	title := locales.ChooseKeyFile()
	dir := keyFileDir(d.path)
	go func() {
		path, err := a.plat.OpenFile(WindowKeyDialog, title, dir)
		if err != nil || path == "" {
			return
		}
		a.post(func() {
			if a.keyUI.dlg == d {
				d.path = path
			}
		})
	}()
}

// keyFileDir is the folder a file dialog for a key starts in: that of
// path, else ~/.ssh when there is one.
func keyFileDir(path string) string {
	if p := strings.TrimSpace(path); p != "" {
		return filepath.Dir(sshx.ExpandHome(p))
	}
	if home, err := os.UserHomeDir(); err == nil {
		if fi, err := os.Stat(filepath.Join(home, ".ssh")); err == nil && fi.IsDir() {
			return filepath.Join(home, ".ssh")
		}
	}
	return ""
}

// keyInfoLine says what a key is: "ED25519 · 256 bits · protected by a
// passphrase".
func keyInfoLine(c *ui.Context, info sshx.KeyInfo) {
	muted := theme.TextMuted
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		parts := []string{info.Type}
		if info.Bits > 0 {
			parts = append(parts, locales.KeyBitsLabel(info.Bits))
		}
		ui.Text(c, strings.Join(parts, " · ")).Font(monoFamily).FontSize(12).TextColor(muted).SingleLine()
		if info.Encrypted {
			ui.Text(c, "·").TextColor(muted)
			ui.Icon(c, icons.Get("lock")).FontSize(12).TextColor(muted)
			ui.Text(c, locales.KeyProtected()).FontSize(12).TextColor(muted).SingleLine()
		}
	})
}

// keyDialogView is the Import or Edit dialog: the key file, the name, the
// passphrase when the key has one, and where the key is kept.
func (a *App) keyDialogView(c *ui.Context) {
	d := a.keyUI.dlg
	if d == nil {
		return
	}
	a.readKeyFile(d)
	errs := a.keyDialogProblems(d)
	submit := false
	input := func(e ui.Element) ui.Element {
		submit = e.Submitted() || submit
		return e
	}
	path := strings.TrimSpace(d.path)
	fileOK := path != "" && d.read == path && !d.reading && d.readErr == nil &&
		(d.infoErr == nil || errors.Is(d.infoErr, sshx.ErrNeedPassphrase))
	ui.Column(c).Fill().Children(func() {
		ui.Column(c).Grow(1).MinHeight(0).Padding(14, 18).Gap(10).Children(func() {
			ui.Form(c, func() {
				fileLabel := locales.FieldKeyFile()
				if d.edit != nil {
					fileLabel = locales.FieldReplaceKeyFile()
				}
				ui.Field(c, fileLabel, func() {
					ui.Column(c).Gap(6).Children(func() {
						ui.Row(c).Gap(8).Children(func() {
							in := ui.TextInput(c, &d.path).Font(monoFamily).Grow(1).MinWidth(0)
							if d.edit == nil {
								in.Placeholder("~/.ssh/id_ed25519").AutoFocus()
							} else {
								in.Placeholder(locales.ReplaceKeyPlaceholder())
							}
							input(in)
							if ui.Button(c, locales.Browse()).Disabled(d.busy).Clicked() {
								a.browseKeyFile(d)
							}
						})
						if fileOK && errs["file"] == "" {
							keyInfoLine(c, d.info)
						}
					})
				}).Error(errs["file"])
				nameField := ui.Field(c, locales.FieldKeyName(), func() {
					in := ui.TextInput(c, &d.name)
					if d.edit != nil {
						in.AutoFocus()
					}
					input(in)
				}).Error(errs["name"])
				if errs["name"] == "" {
					nameField.Description(locales.KeyNameHint())
				}
				if fileOK && d.info.Encrypted {
					pf := ui.Field(c, locales.FieldPassphrase(), func() {
						input(ui.TextInput(c, &d.pass).Password())
					}).Error(errs["pass"])
					if errs["pass"] == "" {
						pf.Description(locales.KeyPassphraseHint())
					}
				}
			})
			ui.Row(c).Gap(8).Padding(10, 12).Radius(6).Background(theme.Accent.Alpha(0.08)).
				Border(1, theme.Accent.Alpha(0.25)).AlignItems(ui.Start).Children(func() {
				ui.Icon(c, icons.Get("info")).FontSize(14).TextColor(theme.Accent)
				ui.Text(c, locales.KeyImportNote(storeName())).FontSize(12).TextColor(theme.Accent).Grow(1).MinWidth(0)
			})
		})
		ui.Row(c).Gap(8).Padding(10, 16).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(theme.Border).Children(func() {
			switch {
			case d.saveErr != nil:
				ui.Text(c, d.saveErr()).TextColor(theme.Danger).Grow(1).MinWidth(0)
			case d.busy:
				ui.Spinner(c)
				ui.Spacer(c)
			default:
				ui.Spacer(c)
			}
			if ui.Button(c, locales.Cancel()).Clicked() {
				a.closeWindow(WindowKeyDialog)
			}
			ok := locales.KeyImport()
			if d.edit != nil {
				ok = locales.Save()
			}
			if ui.PrimaryButton(c, ok).Disabled(d.busy).Clicked() {
				submit = true
			}
		})
	})
	if submit && a.keyUI.dlg == d {
		a.submitKeyDialog(d)
	}
}
