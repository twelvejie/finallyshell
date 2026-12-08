package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// keys.json round-trips, holding only what is not secret, and a missing
// file is an empty ring.
func TestKeysRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FINALLYSHELL_DIR", dir)
	r, err := LoadKeys()
	if err != nil || len(r.Keys) != 0 || r.Version != KeysVersion {
		t.Fatalf("no file: %+v, %v", r, err)
	}
	r.Keys = append(r.Keys,
		&SSHKey{ID: NewKeyID(), Name: "prod-deploy", Type: "ED25519", Bits: 256, Fingerprint: "SHA256:aaa", Encrypted: true, CreatedAt: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)},
		&SSHKey{ID: NewKeyID(), Name: "legacy-jump", Type: "RSA", Bits: 4096, Fingerprint: "SHA256:bbb"},
	)
	if err := SaveKeys(r); err != nil {
		t.Fatal(err)
	}
	got, err := LoadKeys()
	if err != nil || !reflect.DeepEqual(got, r) {
		t.Fatalf("loaded %+v (%v)", got, err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "keys.json"))
	var raw struct {
		Keys []map[string]any `json:"keys"`
	}
	json.Unmarshal(data, &raw)
	for k := range raw.Keys[0] {
		switch k {
		case "id", "name", "type", "bits", "fingerprint", "encrypted", "createdAt":
		default:
			t.Errorf("keys.json has %q", k)
		}
	}
	if id := r.Keys[0].ID; len(id) != 17 || !strings.HasPrefix(id, "k") || id == r.Keys[1].ID {
		t.Errorf("ids %q %q", id, r.Keys[1].ID)
	}
}

// A host finds its key by ID, else by fingerprint, as one synced from a
// device where the key has another ID; a key file host uses none.
func TestKeyResolve(t *testing.T) {
	r := NewKeyRing()
	a := &SSHKey{ID: "ka", Name: "b-key", Fingerprint: "SHA256:aaa"}
	b := &SSHKey{ID: "kb", Name: "A-key", Fingerprint: "SHA256:bbb"}
	r.Keys = []*SSHKey{a, b}
	for _, tc := range []struct {
		name string
		h    Host
		want *SSHKey
	}{
		{"by id", Host{Auth: AuthKey, KeyID: "ka", KeyFingerprint: "SHA256:zzz"}, a},
		{"by fingerprint", Host{Auth: AuthKey, KeyID: "kOther", KeyFingerprint: "SHA256:bbb"}, b},
		{"missing", Host{Auth: AuthKey, KeyID: "kOther", KeyFingerprint: "SHA256:zzz"}, nil},
		{"key file", Host{Auth: AuthKey, KeyPath: "~/.ssh/id_rsa"}, nil},
		{"password", Host{Auth: AuthPassword, KeyID: "ka"}, nil},
	} {
		if got := r.Resolve(&tc.h); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
	if s := r.Sorted(); s[0] != b || s[1] != a {
		t.Errorf("sorted %v", s)
	}
	if r.ByName(" a-KEY ") != b || r.ByName("") != nil {
		t.Error("ByName")
	}
	c := r.Clone()
	c.Keys[0].Name = "x"
	r.Remove("ka")
	if a.Name != "b-key" || len(r.Keys) != 1 || len(c.Keys) != 2 {
		t.Error("Clone or Remove")
	}
}

// A version that does not know a host's key reference keeps it, as it
// keeps every key it does not know.
func TestKeyReferenceKeptByOlderVersions(t *testing.T) {
	var h Host
	in := `{"id":"h","addr":"x","user":"u","auth":"key","keyId":"k1","keyFingerprint":"SHA256:aaa","futureField":1}`
	if err := json.Unmarshal([]byte(in), &h); err != nil {
		t.Fatal(err)
	}
	if h.KeyID != "k1" || h.KeyFingerprint != "SHA256:aaa" || !h.UsesManagedKey() {
		t.Fatalf("%+v", h)
	}
	// As an older build sees it: the reference is among the keys it does
	// not know, and written back.
	delete(hostKeys, "keyid")
	delete(hostKeys, "keyfingerprint")
	defer func() { hostKeys["keyid"], hostKeys["keyfingerprint"] = true, true }()
	var old Host
	json.Unmarshal([]byte(in), &old)
	old.KeyID, old.KeyFingerprint = "", "" // fields it would not have
	out, _ := json.Marshal(old)
	if !strings.Contains(string(out), `"keyId":"k1"`) || !strings.Contains(string(out), `"keyFingerprint":"SHA256:aaa"`) {
		t.Errorf("an older build drops the reference: %s", out)
	}
}
