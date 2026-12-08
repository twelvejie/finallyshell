package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/internal/keystore"
	"finallyshell/internal/sshtest"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
)

// testKeyFile writes a new private key to a file named name in a
// folder of the test's.
func testKeyFile(t *testing.T, spec sshtest.KeySpec, name string) (string, []byte, ssh.PublicKey) {
	t.Helper()
	data, pub := sshtest.NewKey(t, spec)
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, data, pub
}

// untilIn runs posted functions, drawing tt, until cond holds.
func untilIn(t *testing.T, p *fakePlatform, tt *ui.Tester, what string, cond func() bool) {
	t.Helper()
	p.until(t, what, func() bool {
		tt.Frame()
		return cond()
	})
}

// keyManagerWindow opens the key manager over the connection manager and
// shows it.
func keyManagerWindow(t *testing.T, a *App, p *fakePlatform) *ui.Tester {
	t.Helper()
	if !a.windowOpen(WindowManager) {
		a.openManager()
	}
	a.openKeyManager()
	tt := p.show(t, WindowKeys)
	untilIn(t, p, tt, "the store's probe", a.secrets.queue.idle)
	return tt
}

// openImportDialog clicks Import… in the key manager and shows the
// dialog.
func openImportDialog(t *testing.T, a *App, p *fakePlatform, ktt *ui.Tester) *ui.Tester {
	t.Helper()
	if err := ktt.Click(locales.KeyImportButton()); err != nil {
		t.Fatal(err)
	}
	if !a.windowOpen(WindowKeyDialog) {
		t.Fatal("the import dialog did not open")
	}
	dtt := p.show(t, WindowKeyDialog)
	dtt.Frame()
	return dtt
}

// chooseKeyFile types path into the dialog's file field and waits until
// it is read.
func chooseKeyFile(t *testing.T, a *App, p *fakePlatform, dtt *ui.Tester, label, path string) {
	t.Helper()
	typeInto(t, dtt, label, path)
	untilIn(t, p, dtt, "the key file read", func() bool {
		d := a.keyUI.dlg
		return d != nil && !d.reading && d.read == path
	})
}

// importTestKey imports the key at path with pass through the key
// manager's dialog, failing the test unless it is imported.
func importTestKey(t *testing.T, a *App, p *fakePlatform, path, pass string) *config.SSHKey {
	t.Helper()
	ktt := keyManagerWindow(t, a, p)
	dtt := openImportDialog(t, a, p, ktt)
	chooseKeyFile(t, a, p, dtt, locales.FieldKeyFile(), path)
	if pass != "" {
		typeInto(t, dtt, locales.FieldPassphrase(), pass)
	}
	before := len(a.keys.Keys)
	if err := dtt.Click(locales.KeyImport()); err != nil {
		t.Fatal(err)
	}
	untilIn(t, p, dtt, "the import", func() bool { return !a.windowOpen(WindowKeyDialog) || !a.keyUI.dlg.busy })
	if a.windowOpen(WindowKeyDialog) || len(a.keys.Keys) != before+1 {
		dtt.Frame()
		t.Fatalf("not imported; texts %q", dtt.Texts())
	}
	return a.keys.Key(a.keyUI.sel)
}

// storedKey is what the fake credential store holds for the key id.
func storedKey(t *testing.T, p *fakePlatform, id string) (keystore.Secret, error) {
	t.Helper()
	return keystore.Store{B: p.fakeSecrets}.Get(id)
}

// The connection manager's toolbar has "Key manager" after Import,
// which opens the key manager modal to it.
func TestKeyManagerButton(t *testing.T) {
	_, p, tt := openTestManager(t)
	saveShot(t, tt, "keys-manager-button-en.png")
	imp, ok1 := tt.AccessByRole(ui.RoleButton, locales.ImportTitle())
	km, ok2 := tt.AccessByRole(ui.RoleButton, locales.KeyManagerTitle())
	if !ok1 || !ok2 || km.Bounds.X <= imp.Bounds.X || !tt.HasText(locales.KeyManagerShort()) {
		t.Fatalf("Import %v %v, Key manager %v %v; texts %q", imp, ok1, km, ok2, tt.Texts())
	}
	p.SetLocale("zh-Hans")
	tt.Frame()
	if !tt.HasText("密钥管理") {
		t.Errorf("not in Chinese; texts %q", tt.Texts())
	}
	saveShot(t, tt, "keys-manager-button-zh-Hans.png")
	p.SetLocale("")
	tt.Frame()
	if err := tt.Click(locales.KeyManagerTitle()); err != nil {
		t.Fatal(err)
	}
	spec := p.windows[WindowKeys]
	if spec == nil || spec.spec.Parent != WindowManager || !spec.spec.Modal || spec.spec.Title() != locales.KeyManagerTitle() {
		t.Fatalf("key manager window %+v", spec)
	}
}

// At the manager's default width the toolbar holds every button, Keys
// last, in both languages, with text up to 35% larger than the tests'
// fonts draw it (wider fonts, as CI's, or a larger text size), and at
// least 10% of what the buttons take is free before "Show deleted": the
// folder filter and the search field give way first. At 50% larger the
// buttons still fit.
func TestManagerToolbarFits(t *testing.T) {
	saved := *lightTheme
	t.Cleanup(func() { *lightTheme = saved })
	for _, scale := range []float32{1, 1.2, 1.35, 1.5} {
		*lightTheme = saved
		lightTheme.FontSize *= scale
		for _, loc := range []string{"", "zh-Hans"} {
			_, p, tt := openTestManager(t)
			p.SetLocale(loc)
			tt.Frame()
			first, _ := tt.AccessByRole(ui.RoleButton, locales.NewConnection())
			km, ok := tt.AccessByRole(ui.RoleButton, locales.KeyManagerTitle())
			box, _ := tt.AccessByRole(ui.RoleCheckBox, locales.ShowDeleted())
			if !ok || km.Bounds.W == 0 {
				t.Errorf("text ×%.2f %q: Keys in the overflow; texts %q", scale, loc, tt.Texts())
				continue
			}
			used := km.Bounds.X + km.Bounds.W - first.Bounds.X
			free := box.Bounds.X - (km.Bounds.X + km.Bounds.W)
			if scale <= 1.35 && free < 0.10*used {
				t.Errorf("text ×%.2f %q: %.0f free for %.0f of buttons", scale, loc, free, used)
			}
		}
	}
}

// The key manager lists the keys by name, with their type and length;
// the line under the list tells the chosen one's fingerprint, its
// passphrase and how many connections use it. With no key it says so,
// and Edit and Delete are disabled.
func TestKeyManagerList(t *testing.T) {
	a, p, _ := openTestManager(t)
	ktt := keyManagerWindow(t, a, p)
	if !ktt.HasText(locales.KeysEmpty()) || !ktt.HasText(locales.KeysStoredNote(locales.StoreSecretService())) && !ktt.HasText(locales.KeysStoredNote(storeName())) {
		t.Errorf("empty state; texts %q", ktt.Texts())
	}
	for _, label := range []string{locales.Edit(), locales.Delete()} {
		if b, ok := ktt.AccessByRole(ui.RoleButton, label); !ok || !b.Disabled {
			t.Errorf("%s not disabled: %+v", label, b)
		}
	}
	if b, ok := ktt.AccessByRole(ui.RoleButton, locales.KeyImportButton()); !ok || b.Disabled {
		t.Errorf("Import… disabled: %+v", b)
	}
	saveShot(t, ktt, "keys-empty-en.png")
	p.SetLocale("zh-Hans")
	ktt.Frame()
	if !ktt.HasText("还没有密钥。点“导入…”添加一把。") {
		t.Errorf("empty state in Chinese; texts %q", ktt.Texts())
	}
	saveShot(t, ktt, "keys-empty-zh-Hans.png")
	p.SetLocale("")

	// Three keys, of three kinds, the encrypted one used by three hosts.
	a.keys.Keys = append(a.keys.Keys,
		&config.SSHKey{ID: "k1", Name: "prod-deploy", Type: "ED25519", Bits: 256, Fingerprint: "SHA256:" + strings.Repeat("a", 43)},
		&config.SSHKey{ID: "k2", Name: "legacy-jump", Type: "RSA", Bits: 4096, Fingerprint: "SHA256:q3VfZtAAAAAAAAAAAAAAAAAAAAAAAAAAAAAALr8kXw", Encrypted: true},
		&config.SSHKey{ID: "k3", Name: "aws-bastion", Type: "ECDSA", Bits: 384, Fingerprint: "SHA256:" + strings.Repeat("c", 43)},
	)
	for _, id := range []string{"web-1", "web-2", "pg"} {
		h := a.hosts.Host(id)
		h.KeyID, h.KeyFingerprint, h.KeyPath = "k2", "SHA256:q3VfZtAAAAAAAAAAAAAAAAAAAAAAAAAAAAAALr8kXw", ""
	}
	ktt.Frame()
	rows := []string{"aws-bastion", "legacy-jump", "prod-deploy"}
	var ys []float32
	for _, name := range rows {
		r, ok := ktt.Find(name)
		if !ok {
			t.Fatalf("no %s; texts %q", name, ktt.Texts())
		}
		ys = append(ys, r.Y)
	}
	if !slices.IsSorted(ys) {
		t.Errorf("not by name: %v", ys)
	}
	for _, want := range []string{"RSA", "4096", "ECDSA", "384", "ED25519", "256"} {
		if !ktt.HasText(want) {
			t.Errorf("no %q", want)
		}
	}
	if err := ktt.Click("legacy-jump"); err != nil {
		t.Fatal(err)
	}
	ktt.Frame()
	for _, want := range []string{"SHA256:q3VfZt…8kXw", locales.KeyHasPassphrase(), locales.KeyUsedBy(3)} {
		if !ktt.HasText(want) {
			t.Errorf("detail line lacks %q; texts %q", want, ktt.Texts())
		}
	}
	for _, label := range []string{locales.Edit(), locales.Delete()} {
		if b, ok := ktt.AccessByRole(ui.RoleButton, label); !ok || b.Disabled {
			t.Errorf("%s disabled with a key chosen", label)
		}
	}
	saveShot(t, ktt, "keys-list-en.png")
	p.SetLocale("zh-Hans")
	ktt.Frame()
	for _, want := range []string{"有私钥密码", "3 个连接在用", "名称", "类型", "长度", "关闭"} {
		if !ktt.HasText(want) {
			t.Errorf("Chinese lacks %q; texts %q", want, ktt.Texts())
		}
	}
	saveShot(t, ktt, "keys-list-zh-Hans.png")
	p.SetLocale("")
	ktt.Frame()
	if err := ktt.Click("prod-deploy"); err != nil {
		t.Fatal(err)
	}
	ktt.Frame()
	if !ktt.HasText(locales.KeyNoPassphrase()) || !ktt.HasText(locales.KeyUsedBy(0)) {
		t.Errorf("unused key's line; texts %q", ktt.Texts())
	}
	if err := ktt.Click(locales.Close()); err != nil {
		t.Fatal(err)
	}
	if a.windowOpen(WindowKeys) {
		t.Error("Close did not close")
	}
}

// Keys of every kind import, through a store that takes 2,560 bytes an
// entry: the list and keys.json tell their type, length, fingerprint and
// passphrase, the store holds the file's content and its passphrase,
// and keys.json holds no secret.
func TestKeyImport(t *testing.T) {
	a, p := testApp(t)
	p.fakeSecrets.limit = 2560
	logs := captureLog(t)
	for _, tc := range []struct {
		spec      sshtest.KeySpec
		file      string
		name      string
		typ       string
		bits      int
		encrypted bool
	}{
		{sshtest.KeySpec{Kind: "ed25519"}, "id_ed25519", "id_ed25519", "ED25519", 256, false},
		{sshtest.KeySpec{Kind: "rsa", Bits: 2048}, "deploy.pem", "deploy", "RSA", 2048, false},
		{sshtest.KeySpec{Kind: "rsa", Bits: 4096, Passphrase: "s3cret phrase"}, "big.key", "big", "RSA", 4096, true},
		{sshtest.KeySpec{Kind: "ecdsa", Bits: 384, Passphrase: "s3cret phrase"}, "id_ecdsa", "id_ecdsa", "ECDSA", 384, true},
		{sshtest.KeySpec{Kind: "ecdsa", Bits: 256}, "ec", "ec", "ECDSA", 256, false},
		{sshtest.KeySpec{Kind: "rsa", Bits: 2048, LegacyPEM: true, Passphrase: "s3cret phrase"}, "legacy_rsa", "legacy_rsa", "RSA", 2048, true},
	} {
		path, data, pub := testKeyFile(t, tc.spec, tc.file)
		k := importTestKey(t, a, p, path, tc.spec.Passphrase)
		want := config.SSHKey{ID: k.ID, Name: tc.name, Type: tc.typ, Bits: tc.bits, Fingerprint: ssh.FingerprintSHA256(pub), Encrypted: tc.encrypted, CreatedAt: k.CreatedAt}
		if *k != want {
			t.Errorf("%s: key %+v, want %+v", tc.file, *k, want)
		}
		got, err := storedKey(t, p, k.ID)
		if err != nil || !bytes.Equal(got.Key, data) || got.Passphrase != tc.spec.Passphrase {
			t.Errorf("%s: stored %d bytes, passphrase %v, %v", tc.file, len(got.Key), got.Passphrase == tc.spec.Passphrase, err)
		}
	}
	for k, v := range p.secrets() {
		if len(v) > 2560 {
			t.Errorf("%s has %d bytes", k, len(v))
		}
	}
	// keys.json on disk: the six keys, no secret.
	raw, err := os.ReadFile(filepath.Join(config.Dir(), "keys.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "PRIVATE KEY") || strings.Contains(string(raw), "s3cret") {
		t.Errorf("keys.json holds a secret: %s", raw)
	}
	ring, _ := config.LoadKeys()
	if len(ring.Keys) != 6 {
		t.Errorf("keys.json has %d keys", len(ring.Keys))
	}
	ktt := p.show(t, WindowKeys)
	ktt.Frame()
	for _, name := range []string{"big", "deploy", "ec", "id_ecdsa", "id_ed25519", "legacy_rsa"} {
		if !ktt.HasText(name) {
			t.Errorf("list lacks %s", name)
		}
	}
	if s := logs.String(); strings.Contains(s, "PRIVATE KEY") || strings.Contains(s, "s3cret") {
		t.Errorf("logged a secret: %s", s)
	}
}

// captureLog keeps what the log prints during the test.
func captureLog(t *testing.T) *lockedBuffer {
	b := &lockedBuffer{}
	log.SetOutput(b)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return b
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// The dialog shows what the file chosen is at once, and refuses, under
// its field, a wrong passphrase, a key already imported, a name taken, a
// public key and a file that is no key, staying open.
func TestKeyImportErrors(t *testing.T) {
	a, p := testApp(t)
	logs := captureLog(t)
	// In ~/.ssh, as the user would choose it, the path typed with "~".
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	os.Mkdir(filepath.Join(home, ".ssh"), 0o700)
	keyData, pub := sshtest.NewKey(t, sshtest.KeySpec{Kind: "ed25519", Passphrase: "right"})
	path := filepath.Join(home, ".ssh", "prod-deploy")
	os.WriteFile(path, keyData, 0o600)
	ktt := keyManagerWindow(t, a, p)
	dtt := openImportDialog(t, a, p, ktt)
	chooseKeyFile(t, a, p, dtt, locales.FieldKeyFile(), "~/.ssh/prod-deploy")
	for _, want := range []string{"ED25519 · " + locales.KeyBitsLabel(256), locales.KeyProtected(), locales.KeyPassphraseHint(), locales.KeyNameHint()} {
		if !dtt.HasText(want) {
			t.Errorf("no %q; texts %q", want, dtt.Texts())
		}
	}
	if fieldValue(t, dtt, locales.FieldKeyName()) != "prod-deploy" {
		t.Errorf("name %q", fieldValue(t, dtt, locales.FieldKeyName()))
	}
	saveShot(t, dtt, "keys-import-en.png")
	p.SetLocale("zh-Hans")
	dtt.Frame()
	for _, want := range []string{"有私钥密码保护", "256 位", "私钥文件", "浏览…", "导入"} {
		if !dtt.HasText(want) {
			t.Errorf("Chinese lacks %q; texts %q", want, dtt.Texts())
		}
	}
	saveShot(t, dtt, "keys-import-zh-Hans.png")
	p.SetLocale("")
	dtt.Frame()

	// No passphrase, then a wrong one.
	if err := dtt.Click(locales.KeyImport()); err != nil {
		t.Fatal(err)
	}
	dtt.Frame()
	if !dtt.HasText(locales.ErrKeyPassphraseRequired()) || !a.windowOpen(WindowKeyDialog) {
		t.Errorf("no passphrase; texts %q", dtt.Texts())
	}
	typeInto(t, dtt, locales.FieldPassphrase(), "wrong")
	if err := dtt.Click(locales.KeyImport()); err != nil {
		t.Fatal(err)
	}
	untilIn(t, p, dtt, "the passphrase checked", func() bool { return !a.keyUI.dlg.busy })
	pf, _ := dtt.AccessByRole(ui.RoleTextField, locales.FieldPassphrase())
	if !dtt.HasText(locales.ErrWrongPassphrase()) || !pf.Invalid || !a.windowOpen(WindowKeyDialog) || len(a.keys.Keys) != 0 {
		t.Errorf("wrong passphrase; texts %q", dtt.Texts())
	}
	saveShot(t, dtt, "keys-import-wrong-en.png")
	p.SetLocale("zh-Hans")
	dtt.Frame()
	if !dtt.HasText("私钥密码不正确") {
		t.Errorf("Chinese wrong passphrase; texts %q", dtt.Texts())
	}
	saveShot(t, dtt, "keys-import-wrong-zh-Hans.png")
	p.SetLocale("")
	dtt.Frame()
	if len(p.secrets()) != 0 {
		t.Errorf("stored %v", p.secrets())
	}
	typeInto(t, dtt, locales.FieldPassphrase(), "right")
	if err := dtt.Click(locales.KeyImport()); err != nil {
		t.Fatal(err)
	}
	p.until(t, "the import", func() bool { return !a.windowOpen(WindowKeyDialog) })
	if k := a.keys.ByFingerprint(ssh.FingerprintSHA256(pub)); k == nil || k.Name != "prod-deploy" {
		t.Fatalf("keys %+v", a.keys.Keys)
	}

	// The same key again, under another file name: refused at once.
	again := filepath.Join(t.TempDir(), "copy")
	data, _ := os.ReadFile(path)
	os.WriteFile(again, data, 0o600)
	dtt = openImportDialog(t, a, p, ktt)
	chooseKeyFile(t, a, p, dtt, locales.FieldKeyFile(), again)
	if !dtt.HasText(locales.ErrKeyDuplicate("prod-deploy")) {
		t.Errorf("duplicate; texts %q", dtt.Texts())
	}
	// A legacy PEM key's fingerprint is known only with its passphrase:
	// refused once it is given.
	pemPath, pemData, _ := testKeyFile(t, sshtest.KeySpec{Kind: "rsa", Bits: 2048, LegacyPEM: true, Passphrase: "pp"}, "old")
	chooseKeyFile(t, a, p, dtt, locales.FieldKeyFile(), pemPath)
	typeInto(t, dtt, locales.FieldPassphrase(), "pp")
	if err := dtt.Click(locales.KeyImport()); err != nil {
		t.Fatal(err)
	}
	p.until(t, "the import", func() bool { return !a.windowOpen(WindowKeyDialog) })
	pemCopy := filepath.Join(t.TempDir(), "old-copy")
	os.WriteFile(pemCopy, pemData, 0o600)
	dtt = openImportDialog(t, a, p, ktt)
	chooseKeyFile(t, a, p, dtt, locales.FieldKeyFile(), pemCopy)
	typeInto(t, dtt, locales.FieldPassphrase(), "pp")
	if err := dtt.Click(locales.KeyImport()); err != nil {
		t.Fatal(err)
	}
	untilIn(t, p, dtt, "the check", func() bool { return !a.keyUI.dlg.busy })
	if !dtt.HasText(locales.ErrKeyDuplicate("old")) || len(a.keys.Keys) != 2 {
		t.Errorf("duplicate PEM; texts %q", dtt.Texts())
	}

	// A name taken, in any case.
	other, _, _ := testKeyFile(t, sshtest.KeySpec{Kind: "ecdsa", Bits: 256}, "other")
	chooseKeyFile(t, a, p, dtt, locales.FieldKeyFile(), other)
	typeInto(t, dtt, locales.FieldKeyName(), "PROD-deploy")
	dtt.Frame()
	if !dtt.HasText(locales.ErrKeyNameTaken("PROD-deploy")) {
		t.Errorf("name taken; texts %q", dtt.Texts())
	}
	typeInto(t, dtt, locales.FieldKeyName(), "")
	if err := dtt.Click(locales.KeyImport()); err != nil {
		t.Fatal(err)
	}
	dtt.Frame()
	if !dtt.HasText(locales.ErrKeyNameRequired()) || !a.windowOpen(WindowKeyDialog) {
		t.Errorf("no name; texts %q", dtt.Texts())
	}

	// A public key, a text file, a file that is not there.
	pubPath := filepath.Join(t.TempDir(), "id_ed25519.pub")
	os.WriteFile(pubPath, ssh.MarshalAuthorizedKey(pub), 0o600)
	chooseKeyFile(t, a, p, dtt, locales.FieldKeyFile(), pubPath)
	if !dtt.HasText(locales.ErrKeyIsPublic()) {
		t.Errorf("public key; texts %q", dtt.Texts())
	}
	textPath := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(textPath, []byte("hello\n"), 0o600)
	chooseKeyFile(t, a, p, dtt, locales.FieldKeyFile(), textPath)
	if !dtt.HasText(locales.ErrKeyNotPrivate()) {
		t.Errorf("text file; texts %q", dtt.Texts())
	}
	missing := filepath.Join(t.TempDir(), "nope")
	chooseKeyFile(t, a, p, dtt, locales.FieldKeyFile(), missing)
	if !slices.ContainsFunc(dtt.Texts(), func(s string) bool { return strings.HasPrefix(s, locales.ErrReadKey("")) }) {
		t.Errorf("missing file; texts %q", dtt.Texts())
	}
	if err := dtt.Click(locales.KeyImport()); err != nil {
		t.Fatal(err)
	}
	dtt.Frame()
	if len(a.keys.Keys) != 2 || !a.windowOpen(WindowKeyDialog) {
		t.Errorf("imported something: %+v", a.keys.Keys)
	}
	for _, s := range dtt.Texts() {
		if strings.Contains(s, "PRIVATE KEY") || strings.Contains(s, "right") && s != "right" {
			t.Errorf("a text shows a secret: %q", s)
		}
	}
	if s := logs.String(); strings.Contains(s, "PRIVATE KEY") || strings.Contains(s, "right") {
		t.Errorf("logged a secret: %s", s)
	}
}

// Edit renames a key, and replaces its content from another file: the
// hosts using it follow it, by ID, with its new fingerprint.
func TestKeyEdit(t *testing.T) {
	a, p := testApp(t)
	path, _, _ := testKeyFile(t, sshtest.KeySpec{Kind: "ed25519"}, "deploy")
	k := importTestKey(t, a, p, path, "")
	h := &config.Host{ID: "h", Name: "web-1", Addr: "10.0.0.1", User: "root", Auth: config.AuthKey, KeyID: k.ID, KeyFingerprint: k.Fingerprint}
	a.hosts.Add(h)
	saved := savedHosts(a)
	ktt := p.show(t, WindowKeys)
	ktt.Frame()
	if err := ktt.Click(locales.Edit()); err != nil {
		t.Fatal(err)
	}
	dtt := p.show(t, WindowKeyDialog)
	dtt.Frame()
	if p.windows[WindowKeyDialog].spec.Title() != locales.EditKeyTitle() || fieldValue(t, dtt, locales.FieldKeyName()) != "deploy" {
		t.Fatalf("edit dialog; texts %q", dtt.Texts())
	}
	typeInto(t, dtt, locales.FieldKeyName(), "prod-deploy")
	if err := dtt.Click(locales.Save()); err != nil {
		t.Fatal(err)
	}
	if a.windowOpen(WindowKeyDialog) || k.Name != "prod-deploy" || a.keys.Resolve(h) != k {
		t.Fatalf("rename: %+v", k)
	}
	ring, _ := config.LoadKeys()
	if ring.Key(k.ID).Name != "prod-deploy" {
		t.Errorf("keys.json %+v", ring.Keys)
	}

	// Replace the content: a new RSA key with a passphrase.
	newPath, newData, newPub := testKeyFile(t, sshtest.KeySpec{Kind: "rsa", Bits: 4096, Passphrase: "pp"}, "rotated")
	oldFP := k.Fingerprint
	if err := ktt.Click(locales.Edit()); err != nil {
		t.Fatal(err)
	}
	dtt = p.show(t, WindowKeyDialog)
	dtt.Frame()
	chooseKeyFile(t, a, p, dtt, locales.FieldReplaceKeyFile(), newPath)
	if fieldValue(t, dtt, locales.FieldKeyName()) != "prod-deploy" {
		t.Error("the name followed the file")
	}
	typeInto(t, dtt, locales.FieldPassphrase(), "pp")
	if err := dtt.Click(locales.Save()); err != nil {
		t.Fatal(err)
	}
	p.until(t, "the replace", func() bool { return !a.windowOpen(WindowKeyDialog) })
	fp := ssh.FingerprintSHA256(newPub)
	if k.Fingerprint != fp || k.Type != "RSA" || k.Bits != 4096 || !k.Encrypted || fp == oldFP {
		t.Fatalf("replaced %+v", k)
	}
	if h.KeyID != k.ID || h.KeyFingerprint != fp || !strings.Contains(string(*saved), fp) {
		t.Errorf("host %s/%s, saved %s", h.KeyID, h.KeyFingerprint, *saved)
	}
	got, err := storedKey(t, p, k.ID)
	if err != nil || !bytes.Equal(got.Key, newData) || got.Passphrase != "pp" {
		t.Errorf("stored: %v", err)
	}
	// The old content's parts are gone: one manifest and the new parts.
	n := 0
	for key := range p.secrets() {
		if strings.HasPrefix(key, "sshkey/") {
			n++
		}
	}
	if n < 3 || n > 5 {
		t.Errorf("%d entries: %v", n, p.secrets())
	}
}

// Deleting a key in use asks, naming the connections, and removes it
// from the store and keys.json; those connections then show it missing.
func TestKeyDelete(t *testing.T) {
	a, p, _ := openTestManager(t)
	path, _, _ := testKeyFile(t, sshtest.KeySpec{Kind: "rsa", Bits: 2048}, "legacy-jump")
	k := importTestKey(t, a, p, path, "")
	for _, id := range []string{"web-1", "web-2", "pg"} {
		h := a.hosts.Host(id)
		h.KeyID, h.KeyFingerprint, h.KeyPath = k.ID, k.Fingerprint, ""
	}
	ktt := p.show(t, WindowKeys)
	ktt.Frame()
	if err := ktt.Click(locales.Delete()); err != nil {
		t.Fatal(err)
	}
	ktt.Frame()
	for _, want := range []string{locales.DeleteKeyTitle("legacy-jump"), locales.DeleteKeyInUse(3), "web-1, web-2, pg-main", locales.DeleteKeyBody(storeName())} {
		if !ktt.HasText(want) {
			t.Errorf("question lacks %q; texts %q", want, ktt.Texts())
		}
	}
	saveShot(t, ktt, "keys-delete-en.png")
	p.SetLocale("zh-Hans")
	ktt.Frame()
	if !ktt.HasText("3 个连接正在使用这把密钥，删除后它们将无法登录：") || !ktt.HasText("web-1、web-2、pg-main") {
		t.Errorf("Chinese question; texts %q", ktt.Texts())
	}
	saveShot(t, ktt, "keys-delete-zh-Hans.png")
	p.SetLocale("")
	ktt.Frame()
	// Cancel keeps it.
	if err := ktt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	ktt.Frame()
	if a.keyUI.question != nil || len(a.keys.Keys) != 1 {
		t.Fatal("canceled, but deleted")
	}
	if err := ktt.Click(locales.Delete()); err != nil {
		t.Fatal(err)
	}
	ktt.Frame()
	var buttons []ui.AccessInfo
	for _, x := range ktt.AccessAll() {
		if x.Role == ui.RoleButton && x.Name == locales.Delete() {
			buttons = append(buttons, x)
		}
	}
	if len(buttons) == 0 {
		t.Fatalf("buttons %v", buttons)
	}
	b := buttons[len(buttons)-1].Bounds // the question's: the window's is inert under it
	ktt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	untilIn(t, p, ktt, "the delete", func() bool { return !a.keyUI.busy && len(a.keys.Keys) == 0 })
	if _, err := storedKey(t, p, k.ID); !errors.Is(err, keystore.ErrNotFound) || len(p.secrets()) != 0 {
		t.Errorf("store after delete: %v, %v", err, p.secrets())
	}
	ring, _ := config.LoadKeys()
	if len(ring.Keys) != 0 || !ktt.HasText(locales.KeysEmpty()) {
		t.Errorf("keys.json %+v", ring.Keys)
	}
	h := a.hosts.Host("web-1")
	if h.KeyID != k.ID || !a.keyMissing(h) {
		t.Errorf("host after delete %+v", h)
	}
	a.closeWindow(WindowKeys)
	a.editConnection(h)
	ett := editorWindow(t, a, p)
	if !ett.HasText(locales.KeyNotFound()) || !ett.HasText(locales.ErrKeyNotHereEditor(shortFingerprint(k.Fingerprint))) {
		t.Errorf("editor; texts %q", ett.Texts())
	}
}

// A key deleted unused asks with the second sentence alone.
func TestKeyDeleteUnused(t *testing.T) {
	a, p := testApp(t)
	path, _, _ := testKeyFile(t, sshtest.KeySpec{Kind: "ed25519"}, "spare")
	importTestKey(t, a, p, path, "")
	ktt := p.show(t, WindowKeys)
	ktt.Frame()
	if err := ktt.Click(locales.Delete()); err != nil {
		t.Fatal(err)
	}
	ktt.Frame()
	if ktt.HasText(locales.DeleteKeyInUse(0)) || !ktt.HasText(locales.DeleteKeyBody(storeName())) {
		t.Errorf("texts %q", ktt.Texts())
	}
}

// Without a credential store the key manager says importing is not
// possible, and Import… is disabled.
func TestKeyManagerNoStore(t *testing.T) {
	a, p := testApp(t)
	p.fakeSecrets.down = true
	ktt := keyManagerWindow(t, a, p)
	untilIn(t, p, ktt, "the probe", func() bool { return a.secretsUnavailable() })
	if !ktt.HasText(locales.KeysNoStore(storeName())) {
		t.Errorf("texts %q", ktt.Texts())
	}
	if b, ok := ktt.AccessByRole(ui.RoleButton, locales.KeyImportButton()); !ok || !b.Disabled {
		t.Errorf("Import… enabled: %+v", b)
	}
	// A host whose key is listed but cannot be read says why as it
	// connects.
	a.keys.Keys = append(a.keys.Keys, &config.SSHKey{ID: "k1", Name: "prod", Type: "ED25519", Fingerprint: "SHA256:x"})
	h := &config.Host{ID: "h", Addr: "127.0.0.1", Port: 1, User: "u", Auth: config.AuthKey, KeyID: "k1", KeyFingerprint: "SHA256:x", NoMonitor: true}
	a.hosts.Add(h)
	a.openSession(h)
	s := a.current()
	p.until(t, "the failure", func() bool { return s.status == statusFailed })
	if got := describeError(s.err); got != locales.ErrKeyStoreUnavailable("prod", storeName()) || a.pwOpen {
		t.Errorf("error %q, prompt %v", got, a.pwOpen)
	}
}

// The editor's Key select lists the keys by name, then "Key file": a key
// hides the passphrase and "Remember passphrase", "Key file" shows the
// key file's row as before. A new host starts on the first key.
func TestEditorKeySelect(t *testing.T) {
	a, p := testApp(t)
	saved := savedHosts(a)
	a.keys.Keys = append(a.keys.Keys,
		&config.SSHKey{ID: "k1", Name: "prod-deploy", Type: "ED25519", Bits: 256, Fingerprint: "SHA256:aaa"},
		&config.SSHKey{ID: "k2", Name: "legacy-jump", Type: "RSA", Bits: 4096, Fingerprint: "SHA256:bbb", Encrypted: true},
		&config.SSHKey{ID: "k3", Name: "aws-bastion", Type: "ECDSA", Bits: 384, Fingerprint: "SHA256:ccc"},
	)
	a.newConnection()
	tt := editorWindow(t, a, p)
	typeInto(t, tt, locales.FieldHost(), "203.0.113.10")
	choose(t, tt, locales.FieldAuth(), locales.AuthKey())
	if a.editor.key.id != "k3" || !tt.HasText("aws-bastion") || !tt.HasText(locales.KeyPassphraseSaved()) {
		t.Fatalf("new host's key %+v; texts %q", a.editor.key, tt.Texts())
	}
	for _, gone := range []string{locales.FieldPassphrase(), locales.RememberPassphrase(), locales.Browse()} {
		if tt.HasText(gone) {
			t.Errorf("%q shows with a key chosen", gone)
		}
	}
	choose(t, tt, locales.FieldKey(), "prod-deploy")
	if a.editor.key.id != "k1" {
		t.Fatalf("chose %+v", a.editor.key)
	}
	// Open, it lists the keys with their type and length, then "Key file".
	sel, _ := tt.AccessByRole(ui.RolePopUpButton, locales.FieldKey())
	tt.ClickAt(sel.Bounds.X+sel.Bounds.W/2, sel.Bounds.Y+sel.Bounds.H/2)
	tt.Frame()
	for _, want := range []string{"aws-bastion", "legacy-jump", "RSA 4096", "ECDSA 384", "ED25519 256", locales.KeyFileChoice()} {
		if !tt.HasText(want) {
			t.Errorf("open select lacks %q; texts %q", want, tt.Texts())
		}
	}
	saveShot(t, tt, "keys-editor-open-en.png")
	p.SetLocale("zh-Hans")
	tt.Frame()
	saveShot(t, tt, "keys-editor-open-zh-Hans.png")
	p.SetLocale("")
	tt.Frame()
	if err := tt.Click("ED25519 256"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.editor.key.id != "k1" || tt.HasText("RSA 4096") {
		t.Fatalf("closing the select changed %+v", a.editor.key)
	}
	saveShot(t, tt, "keys-editor-managed-en.png")
	p.SetLocale("zh-Hans")
	tt.Frame()
	if !tt.HasText("密钥") || !tt.HasText("私钥密码随密钥保存，这里不用填。") {
		t.Errorf("Chinese; texts %q", tt.Texts())
	}
	saveShot(t, tt, "keys-editor-managed-zh-Hans.png")
	p.SetLocale("")
	tt.Frame()
	if err := tt.Click(locales.Ok()); err != nil {
		t.Fatal(err)
	}
	var h *config.Host
	for _, x := range a.hosts.Hosts {
		h = x
	}
	if h.KeyID != "k1" || h.KeyFingerprint != "SHA256:aaa" || h.KeyPath != "" || h.Auth != config.AuthKey {
		t.Fatalf("saved %+v", h)
	}
	if !strings.Contains(string(*saved), `"keyId":"k1"`) || !strings.Contains(string(*saved), `"keyFingerprint":"SHA256:aaa"`) {
		t.Errorf("hosts.json %s", *saved)
	}

	// "Key file": the path row comes back, and saving drops the key.
	a.editConnection(h)
	tt = editorWindow(t, a, p)
	choose(t, tt, locales.FieldKey(), locales.KeyFileChoice())
	if !tt.HasText(locales.Browse()) || !tt.HasText(locales.RememberPassphrase()) {
		t.Fatalf("key file rows; texts %q", tt.Texts())
	}
	typeInto(t, tt, locales.FieldKeyFile(), "~/.ssh/id_rsa")
	saveShot(t, tt, "keys-editor-file-en.png")
	p.SetLocale("zh-Hans")
	tt.Frame()
	if !tt.HasText("私钥文件") || !tt.HasText("浏览…") {
		t.Errorf("Chinese; texts %q", tt.Texts())
	}
	saveShot(t, tt, "keys-editor-file-zh-Hans.png")
	p.SetLocale("")
	tt.Frame()
	if err := tt.Click(locales.Ok()); err != nil {
		t.Fatal(err)
	}
	if h.KeyID != "" || h.KeyFingerprint != "" || h.KeyPath != "~/.ssh/id_rsa" {
		t.Fatalf("saved %+v", h)
	}
}

// A host with a key file is unchanged by the key manager: its editor
// shows "Key file" with its path, and saving keeps it as it was.
func TestEditorKeyFileHostUnchanged(t *testing.T) {
	a, p := testApp(t)
	a.keys.Keys = append(a.keys.Keys, &config.SSHKey{ID: "k1", Name: "prod", Type: "ED25519", Fingerprint: "SHA256:aaa"})
	h := &config.Host{ID: "h", Addr: "10.0.0.1", Port: 22, User: "root", Auth: config.AuthKey, KeyPath: "~/.ssh/id_rsa"}
	a.hosts.Add(h)
	before, _ := json.Marshal(h)
	a.editConnection(h)
	tt := editorWindow(t, a, p)
	if !a.editor.key.file() || fieldValue(t, tt, locales.FieldKeyFile()) != "~/.ssh/id_rsa" || !tt.HasText(locales.KeyFileChoice()) {
		t.Fatalf("choice %+v; texts %q", a.editor.key, tt.Texts())
	}
	if err := tt.Click(locales.Ok()); err != nil {
		t.Fatal(err)
	}
	if after, _ := json.Marshal(h); !bytes.Equal(before, after) {
		t.Errorf("changed:\n%s\n%s", before, after)
	}
}

// A connection using a managed key logs in, without asking anything,
// also after its file is deleted, and through a jump host using one; the
// errors of failed logins hold no secret.
func TestManagedKeyLogin(t *testing.T) {
	srv, jump := sshtest.Start(t), sshtest.Start(t)
	a, p := testApp(t)
	t.Cleanup(a.CloseAll)
	logs := captureLog(t)
	path, _, pub := testKeyFile(t, sshtest.KeySpec{Kind: "rsa", Bits: 4096, Passphrase: "pp"}, "deploy")
	jpath, _, jpub := testKeyFile(t, sshtest.KeySpec{Kind: "ed25519"}, "jump")
	srv.AcceptKey(pub)
	jump.AcceptKey(jpub)
	p.fakeSecrets.limit = 2560
	k := importTestKey(t, a, p, path, "pp")
	jk := importTestKey(t, a, p, jpath, "")
	os.Remove(path)
	os.Remove(jpath)
	h := &config.Host{ID: "h", Name: "web-1", Addr: srv.Host, Port: srv.Port, User: "tester", Auth: config.AuthKey, KeyID: k.ID, KeyFingerprint: k.Fingerprint, NoMonitor: true}
	a.hosts.Add(h)
	if need := a.missingSecret(h); need != nil {
		t.Fatalf("needs %+v", need)
	}
	a.openSession(h)
	s := a.current()
	if answerHostKeys(t, p, s); s.status != statusConnected || a.pwOpen {
		t.Fatalf("%s, prompt %v", describeError(s.err), a.pwOpen)
	}
	p.until(t, "the key login", func() bool { return len(srv.KeyLogins()) == 1 })
	if srv.KeyLogins()[0] != ssh.FingerprintSHA256(pub) {
		t.Errorf("logged in with %v", srv.KeyLogins())
	}
	if _, ok := p.secrets()[hostSecretKey("h", secretPassphrase)]; ok {
		t.Error("a host passphrase stored")
	}

	// Through a jump host that uses a managed key too.
	j := &config.Host{ID: "j", Name: "jump-1", Addr: jump.Host, Port: jump.Port, User: "hop", Auth: config.AuthKey, KeyID: jk.ID, KeyFingerprint: jk.Fingerprint, NoMonitor: true}
	a.hosts.Add(j)
	h.Proxy = jumpTo("j")
	a.reconnect(s)
	if answerHostKeys(t, p, s); s.status != statusConnected || a.pwOpen {
		t.Fatalf("through the jump host: %s", describeError(s.err))
	}
	p.until(t, "the key logins", func() bool { return len(jump.KeyLogins()) == 1 && len(srv.KeyLogins()) == 2 })

	// The jump host's key deleted: connecting says which host lacks it,
	// at once, asking nothing.
	a.keys.Remove(jk.ID)
	a.reconnect(s)
	p.until(t, "the failure", func() bool { return s.status == statusFailed })
	if got := describeError(s.err); got != locales.ErrKeyNotHere("jump-1") || a.pwOpen {
		t.Errorf("error %q, prompt %v", got, a.pwOpen)
	}
	// The store losing the host's key: the same.
	a.keys.Keys = append(a.keys.Keys, jk)
	keystore.Store{B: p.fakeSecrets}.Delete(k.ID)
	a.reconnect(s)
	p.until(t, "the failure", func() bool { return s.status == statusFailed })
	if got := describeError(s.err); got != locales.ErrKeyNotHere("web-1") || a.pwOpen {
		t.Errorf("error %q, prompt %v", got, a.pwOpen)
	}
	if out := logs.String(); strings.Contains(out, "PRIVATE KEY") || strings.Contains(out, "pp\"") {
		t.Errorf("logged a secret: %s", out)
	}
}

// A host synced from a device where its key has another ID shows the key
// missing, in the editor and as it connects, and works once the same key
// is imported here, keeping the other device's ID as it is saved.
func TestSyncedHostMissingKey(t *testing.T) {
	srv := sshtest.Start(t)
	a, p := testApp(t)
	t.Cleanup(a.CloseAll)
	path, _, pub := testKeyFile(t, sshtest.KeySpec{Kind: "ecdsa", Bits: 256}, "aws-bastion")
	srv.AcceptKey(pub)
	fp := ssh.FingerprintSHA256(pub)
	// As the sync brings it: the raw JSON of another device.
	var h config.Host
	raw := `{"id":"h","name":"bastion","addr":"` + srv.Host + `","port":` + itoa(srv.Port) + `,"user":"u","auth":"key","keyId":"kOtherDevice","keyFingerprint":"` + fp + `","noMonitor":true}`
	if err := json.Unmarshal([]byte(raw), &h); err != nil {
		t.Fatal(err)
	}
	a.hosts.Add(&h)
	if !a.keyMissing(&h) {
		t.Fatal("not missing")
	}
	a.editConnection(&h)
	tt := editorWindow(t, a, p)
	if !tt.HasText(locales.KeyNotFound()) {
		t.Errorf("editor; texts %q", tt.Texts())
	}
	saveShot(t, tt, "keys-editor-missing-en.png")
	p.SetLocale("zh-Hans")
	tt.Frame()
	if !tt.HasText("找不到密钥") {
		t.Errorf("Chinese; texts %q", tt.Texts())
	}
	saveShot(t, tt, "keys-editor-missing-zh-Hans.png")
	p.SetLocale("")
	tt.Frame()
	// The rest of the host can still be edited and saved: the key's
	// reference stays as it was.
	saved := savedHosts(a)
	typeInto(t, tt, locales.FieldPort(), "2222")
	tt.Key(0, ui.KeyTab)
	if err := tt.Click(locales.Ok()); err != nil {
		t.Fatal(err)
	}
	if a.windowOpen(WindowEditor) || h.Port != 2222 || h.KeyID != "kOtherDevice" || h.KeyFingerprint != fp || h.KeyPath != "" {
		t.Fatalf("saving with the key missing: open %v, %+v", a.windowOpen(WindowEditor), h)
	}
	if !strings.Contains(string(*saved), `"keyId":"kOtherDevice"`) || !strings.Contains(string(*saved), `"keyFingerprint":"`+fp+`"`) {
		t.Errorf("hosts.json %s", *saved)
	}
	h.Port = srv.Port

	a.openSession(&h)
	s := a.current()
	p.until(t, "the failure", func() bool { return s.status == statusFailed })
	if got := describeError(s.err); got != locales.ErrKeyNotHere("bastion") || a.pwOpen {
		t.Fatalf("error %q", got)
	}

	// The same key imported here, under another ID: it works.
	k := importTestKey(t, a, p, path, "")
	if k.ID == "kOtherDevice" || a.keyMissing(&h) || a.keys.Resolve(&h) != k {
		t.Fatalf("not resolved: %+v", k)
	}
	a.reconnect(s)
	if answerHostKeys(t, p, s); s.status != statusConnected {
		t.Fatal(describeError(s.err))
	}
	a.editConnection(&h)
	tt = editorWindow(t, a, p)
	if tt.HasText(locales.KeyNotFound()) || !tt.HasText("aws-bastion") {
		t.Errorf("editor after import; texts %q", tt.Texts())
	}
	if err := tt.Click(locales.Ok()); err != nil {
		t.Fatal(err)
	}
	if h.KeyID != "kOtherDevice" || h.KeyFingerprint != fp {
		t.Errorf("the reference changed: %s %s", h.KeyID, h.KeyFingerprint)
	}
	// The synced payload carries the reference, never keys.json.
	payload := a.localPayload()
	if !strings.Contains(string(payload.Hosts[0]), `"keyId":"kOtherDevice"`) {
		t.Errorf("payload host %s", payload.Hosts[0])
	}
	all, _ := json.Marshal(payload)
	if strings.Contains(string(all), k.ID) || strings.Contains(string(all), "PRIVATE") {
		t.Errorf("payload holds the key manager: %s", all)
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// openEditKeyDialog clicks Edit in the key manager on the key chosen.
func openEditKeyDialog(t *testing.T, a *App, p *fakePlatform) *ui.Tester {
	t.Helper()
	ktt := p.show(t, WindowKeys)
	ktt.Frame()
	if err := ktt.Click(locales.Edit()); err != nil {
		t.Fatal(err)
	}
	dtt := p.show(t, WindowKeyDialog)
	dtt.Frame()
	return dtt
}

// A replace whose keys.json cannot be saved leaves the store and
// keys.json as they were: the old key, with its passphrase, still logs
// in.
func TestKeyReplaceRollback(t *testing.T) {
	srv := sshtest.Start(t)
	a, p := testApp(t)
	t.Cleanup(a.CloseAll)
	path, oldData, oldPub := testKeyFile(t, sshtest.KeySpec{Kind: "ed25519", Passphrase: "old"}, "deploy")
	srv.AcceptKey(oldPub)
	k := importTestKey(t, a, p, path, "old")
	before := *k
	h := &config.Host{ID: "h", Name: "web-1", Addr: srv.Host, Port: srv.Port, User: "u", Auth: config.AuthKey, KeyID: k.ID, KeyFingerprint: k.Fingerprint, NoMonitor: true}
	a.hosts.Add(h)
	a.saveKeys = func(*config.KeyRing) error { return errors.New("disk full") }

	newPath, _, _ := testKeyFile(t, sshtest.KeySpec{Kind: "rsa", Bits: 2048}, "rotated")
	dtt := openEditKeyDialog(t, a, p)
	chooseKeyFile(t, a, p, dtt, locales.FieldReplaceKeyFile(), newPath)
	if err := dtt.Click(locales.Save()); err != nil {
		t.Fatal(err)
	}
	untilIn(t, p, dtt, "the rollback", func() bool {
		d := a.keyUI.dlg
		return d != nil && !d.busy && d.saveErr != nil && a.secrets.queue.idle()
	})
	if !a.windowOpen(WindowKeyDialog) || !dtt.HasText(locales.ErrSaveFailed("disk full")) {
		t.Errorf("dialog; texts %q", dtt.Texts())
	}
	got, err := storedKey(t, p, k.ID)
	if err != nil || !bytes.Equal(got.Key, oldData) || got.Passphrase != "old" {
		t.Fatalf("store after the failed replace: %v", err)
	}
	if *a.keys.Key(k.ID) != before || h.KeyFingerprint != before.Fingerprint {
		t.Errorf("key %+v, host %s", *a.keys.Key(k.ID), h.KeyFingerprint)
	}
	if ring, _ := config.LoadKeys(); ring.Key(k.ID).Fingerprint != before.Fingerprint || ring.Key(k.ID).Type != before.Type || !ring.Key(k.ID).CreatedAt.Equal(before.CreatedAt) {
		t.Errorf("keys.json %+v", *ring.Key(k.ID))
	}
	n := 0
	for key := range p.secrets() {
		if strings.HasPrefix(key, "sshkey/") {
			n++
		}
	}
	if n != 2 { // the manifest and one part
		t.Errorf("%d entries: %v", n, p.secrets())
	}
	a.closeWindow(WindowKeyDialog)
	a.openSession(h)
	s := a.current()
	if answerHostKeys(t, p, s); s.status != statusConnected {
		t.Fatalf("the old key: %s", describeError(s.err))
	}
}

// A replace whose hosts.json cannot be saved says so, as the editor does,
// keeping the dialog open; Save again saves the hosts' new fingerprint.
func TestKeyReplaceHostsSaveFails(t *testing.T) {
	a, p := testApp(t)
	path, _, _ := testKeyFile(t, sshtest.KeySpec{Kind: "ed25519"}, "deploy")
	k := importTestKey(t, a, p, path, "")
	h := &config.Host{ID: "h", Name: "web-1", Addr: "10.0.0.1", User: "u", Auth: config.AuthKey, KeyID: "kOther", KeyFingerprint: k.Fingerprint}
	a.hosts.Add(h)
	a.saveHosts = func(*config.Store) error { return errors.New("read-only") }
	newPath, _, newPub := testKeyFile(t, sshtest.KeySpec{Kind: "ecdsa", Bits: 256}, "rotated")
	fp := ssh.FingerprintSHA256(newPub)
	dtt := openEditKeyDialog(t, a, p)
	chooseKeyFile(t, a, p, dtt, locales.FieldReplaceKeyFile(), newPath)
	if err := dtt.Click(locales.Save()); err != nil {
		t.Fatal(err)
	}
	untilIn(t, p, dtt, "the save", func() bool { d := a.keyUI.dlg; return d != nil && !d.busy && d.saveErr != nil })
	if !a.windowOpen(WindowKeyDialog) || !dtt.HasText(locales.ErrSaveFailed("read-only")) {
		t.Fatalf("dialog; texts %q", dtt.Texts())
	}
	if k.Fingerprint != fp || h.KeyID != k.ID || h.KeyFingerprint != fp {
		t.Errorf("key %s, host %s %s", k.Fingerprint, h.KeyID, h.KeyFingerprint)
	}
	saved := savedHosts(a)
	if err := dtt.Click(locales.Save()); err != nil {
		t.Fatal(err)
	}
	p.until(t, "the save", func() bool { return !a.windowOpen(WindowKeyDialog) })
	if !strings.Contains(string(*saved), `"keyFingerprint":"`+fp+`"`) || !strings.Contains(string(*saved), `"keyId":"`+k.ID+`"`) {
		t.Errorf("hosts.json %s", *saved)
	}
}

// An import whose store write is pending finishes after its dialog was
// closed, without touching the dialog opened since.
func TestKeyImportDialogClosedWhileStoring(t *testing.T) {
	a, p := testApp(t)
	path, _, pub := testKeyFile(t, sshtest.KeySpec{Kind: "ed25519"}, "first")
	ktt := keyManagerWindow(t, a, p)
	dtt := openImportDialog(t, a, p, ktt)
	chooseKeyFile(t, a, p, dtt, locales.FieldKeyFile(), path)
	gate := make(chan struct{})
	p.fakeSecrets.mu.Lock()
	p.fakeSecrets.gate = gate
	p.fakeSecrets.mu.Unlock()
	if err := dtt.Click(locales.KeyImport()); err != nil {
		t.Fatal(err)
	}
	p.until(t, "the store's write waiting", func() bool { return p.atGate() > 0 })
	if err := dtt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	if a.windowOpen(WindowKeyDialog) {
		t.Fatal("Cancel did not close")
	}
	dtt = openImportDialog(t, a, p, ktt)
	typeInto(t, dtt, locales.FieldKeyName(), "second")
	d := a.keyUI.dlg
	p.fakeSecrets.mu.Lock()
	p.fakeSecrets.gate = nil
	p.fakeSecrets.mu.Unlock()
	close(gate)
	untilIn(t, p, dtt, "the first import", func() bool { return len(a.keys.Keys) == 1 && a.secrets.queue.idle() })
	if !a.windowOpen(WindowKeyDialog) || a.keyUI.dlg != d || d.name != "second" || d.busy || d.saveErr != nil {
		t.Fatalf("the new dialog: open %v, %+v", a.windowOpen(WindowKeyDialog), d)
	}
	if k := a.keys.Keys[0]; k.Name != "first" || k.Fingerprint != ssh.FingerprintSHA256(pub) || a.keyUI.sel != k.ID {
		t.Errorf("first key %+v", k)
	}
	ktt.Frame()
	if !ktt.HasText("first") {
		t.Errorf("list; texts %q", ktt.Texts())
	}
	if ring, _ := config.LoadKeys(); len(ring.Keys) != 1 {
		t.Errorf("keys.json %+v", ring.Keys)
	}
}
