package config

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// KeysVersion is the version of keys.json this build writes:
//
//	{"version": 1, "keys": [{"id": "k…", "name": "prod-deploy", "type": "ED25519", "bits": 256,
//	  "fingerprint": "SHA256:…", "encrypted": true, "createdAt": "…"}]}
const KeysVersion = 1

// SSHKey is a private key of the key manager: what the app knows of it
// that is not secret. The key itself and its passphrase are in the
// system's credential store, under the key's ID (internal/keystore).
// keys.json stays on this device: it is not in hosts.json, nor synced.
type SSHKey struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Type is the key's algorithm as the list shows it: RSA, ECDSA,
	// ED25519, DSA.
	Type string `json:"type"`
	// Bits is the key's length: 0 where it is not known.
	Bits int `json:"bits,omitempty"`
	// Fingerprint is the SHA256 fingerprint of the public key, as
	// ssh-keygen -l shows it: "SHA256:…". Hosts synced from another
	// device find their key by it (Host.KeyFingerprint).
	Fingerprint string `json:"fingerprint"`
	// Encrypted says the key has a passphrase, which is stored with it.
	Encrypted bool      `json:"encrypted,omitempty"`
	CreatedAt time.Time `json:"createdAt,omitzero"`
}

// KeyRing is the content of keys.json: the key manager's keys.
type KeyRing struct {
	Version int       `json:"version"`
	Keys    []*SSHKey `json:"keys"`
}

// NewKeyRing is an empty key ring.
func NewKeyRing() *KeyRing { return &KeyRing{Version: KeysVersion} }

// NewKeyID returns a random ID for a new key: "k" and 16 hex digits.
func NewKeyID() string {
	var b [8]byte
	rand.Read(b[:])
	return "k" + hex.EncodeToString(b[:])
}

// Key is the key with the ID, nil for none.
func (r *KeyRing) Key(id string) *SSHKey {
	if r == nil || id == "" {
		return nil
	}
	for _, k := range r.Keys {
		if k.ID == id {
			return k
		}
	}
	return nil
}

// ByFingerprint is the key with the fingerprint, nil for none.
func (r *KeyRing) ByFingerprint(fp string) *SSHKey {
	if r == nil || fp == "" {
		return nil
	}
	for _, k := range r.Keys {
		if k.Fingerprint == fp {
			return k
		}
	}
	return nil
}

// ByName is the key named name, ignoring case and the spaces around it,
// nil for none.
func (r *KeyRing) ByName(name string) *SSHKey {
	name = strings.TrimSpace(name)
	if r == nil || name == "" {
		return nil
	}
	for _, k := range r.Keys {
		if strings.EqualFold(k.Name, name) {
			return k
		}
	}
	return nil
}

// Resolve is the key h logs in with, when it uses one of the key
// manager's: the key with its ID, else, for a host synced from a device
// where the key has another ID, the key with its fingerprint. nil when
// h uses no managed key, or this device does not have it.
func (r *KeyRing) Resolve(h *Host) *SSHKey {
	if !h.UsesManagedKey() {
		return nil
	}
	if k := r.Key(h.KeyID); k != nil {
		return k
	}
	return r.ByFingerprint(h.KeyFingerprint)
}

// Sorted are the keys by name, as the lists show them.
func (r *KeyRing) Sorted() []*SSHKey {
	if r == nil {
		return nil
	}
	out := slices.Clone(r.Keys)
	slices.SortStableFunc(out, func(a, b *SSHKey) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// Remove takes the key with the ID out.
func (r *KeyRing) Remove(id string) {
	r.Keys = slices.DeleteFunc(r.Keys, func(k *SSHKey) bool { return k.ID == id })
}

// Clone is a copy of r sharing nothing with it.
func (r *KeyRing) Clone() *KeyRing {
	c := &KeyRing{Version: r.Version}
	for _, k := range r.Keys {
		kc := *k
		c.Keys = append(c.Keys, &kc)
	}
	return c
}

func keysPath() string { return filepath.Join(Dir(), "keys.json") }

// LoadKeys reads keys.json: an empty ring when there is none, or it
// cannot be read.
func LoadKeys() (*KeyRing, error) {
	data, err := os.ReadFile(keysPath())
	if os.IsNotExist(err) {
		return NewKeyRing(), nil
	}
	if err != nil {
		return NewKeyRing(), err
	}
	r := NewKeyRing()
	if err := json.Unmarshal(data, r); err != nil {
		return NewKeyRing(), err
	}
	r.Keys = slices.DeleteFunc(r.Keys, func(k *SSHKey) bool { return k == nil || k.ID == "" })
	return r, nil
}

// SaveKeys writes r as keys.json, replacing the file at once.
func SaveKeys(r *KeyRing) error {
	v := *r
	v.Version = max(v.Version, KeysVersion)
	if v.Keys == nil {
		v.Keys = []*SSHKey{}
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(keysPath(), append(data, '\n'))
}
