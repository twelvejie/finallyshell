package keystore

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// limitedStore is a credential store that refuses entries over limit
// bytes, as Windows' Credential Manager (2,560), and fails the set or
// delete calls failSet/failDelete names, counting from 1.
type limitedStore struct {
	limit      int
	m          map[string]string
	sets, dels int
	failSet    int
	failDelete int
	down       bool
}

func newLimited() *limitedStore { return &limitedStore{limit: 2560, m: map[string]string{}} }

func (s *limitedStore) SecretGet(k string) (string, bool, error) {
	if s.down {
		return "", false, errors.ErrUnsupported
	}
	v, ok := s.m[k]
	return v, ok, nil
}

func (s *limitedStore) SecretSet(k, v string) error {
	if s.down {
		return errors.ErrUnsupported
	}
	s.sets++
	if s.sets == s.failSet {
		return errors.New("the user canceled")
	}
	if len(v) > s.limit {
		return fmt.Errorf("secret %q has %d bytes, more than %d", k, len(v), s.limit)
	}
	s.m[k] = v
	return nil
}

func (s *limitedStore) SecretDelete(k string) error {
	if s.down {
		return errors.ErrUnsupported
	}
	s.dels++
	if s.dels == s.failDelete {
		return errors.New("delete failed")
	}
	delete(s.m, k)
	return nil
}

func rsaPEM(t *testing.T, bits int) []byte {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)})
}

// An RSA 4096 key, over 3 KB in PEM, round-trips through a store of
// 2,560 bytes an entry, in several parts, none over the limit.
func TestRSA4096RoundTripsUnderTheLimit(t *testing.T) {
	b := newLimited()
	st := Store{b}
	key := rsaPEM(t, 4096)
	if len(key) <= 2560 {
		t.Fatalf("the key has %d bytes: no need to split it", len(key))
	}
	if err := st.Put("k1", Secret{Key: key, Passphrase: "pass phrase ✓"}); err != nil {
		t.Fatal(err)
	}
	parts := 0
	for k, v := range b.m {
		if len(v) > 2560 {
			t.Errorf("%s has %d bytes", k, len(v))
		}
		if strings.HasPrefix(k, "sshkey/k1/") {
			parts++
		}
	}
	if parts < 2 {
		t.Errorf("%d parts: %v", parts, keys(b.m))
	}
	got, err := st.Get("k1")
	if err != nil || !bytes.Equal(got.Key, key) || got.Passphrase != "pass phrase ✓" {
		t.Fatalf("got %d bytes, %q, %v", len(got.Key), got.Passphrase, err)
	}
	got.Wipe()
	if got.Key != nil {
		t.Error("not wiped")
	}
	if err := st.Delete("k1"); err != nil || len(b.m) != 0 {
		t.Fatalf("after delete %v (%v)", keys(b.m), err)
	}
	if _, err := st.Get("k1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted key: %v", err)
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// A write that fails half way leaves nothing, or the old key, never half
// a key that looks whole.
func TestFailedWriteLeavesNoHalfKey(t *testing.T) {
	key := rsaPEM(t, 4096)
	for fail := 1; fail <= 4; fail++ {
		b := newLimited()
		b.failSet = fail
		st := Store{b}
		err := st.Put("k1", Secret{Key: key})
		if err == nil {
			if fail <= 3 { // two or three parts and the manifest
				if _, gerr := st.Get("k1"); gerr != nil {
					t.Errorf("fail %d: written but %v", fail, gerr)
				}
			}
			continue
		}
		if _, gerr := st.Get("k1"); !errors.Is(gerr, ErrNotFound) {
			t.Errorf("fail %d: after a failed write, Get says %v", fail, gerr)
		}
		if len(b.m) != 0 {
			t.Errorf("fail %d: left %v", fail, keys(b.m))
		}
	}

	// Replacing: a failure keeps the old key whole.
	b := newLimited()
	st := Store{b}
	old := rsaPEM(t, 2048)
	if err := st.Put("k1", Secret{Key: old, Passphrase: "a"}); err != nil {
		t.Fatal(err)
	}
	b.failSet = b.sets + 2
	if err := st.Put("k1", Secret{Key: key}); err == nil {
		t.Fatal("no error")
	}
	got, err := st.Get("k1")
	if err != nil || !bytes.Equal(got.Key, old) || got.Passphrase != "a" {
		t.Fatalf("old key after a failed replace: %v", err)
	}
	// And a replace that works deletes the old parts.
	if err := st.Put("k1", Secret{Key: key}); err != nil {
		t.Fatal(err)
	}
	if got, err := st.Get("k1"); err != nil || !bytes.Equal(got.Key, key) || got.Passphrase != "" {
		t.Fatalf("replaced: %v", err)
	}
	for k := range b.m {
		if strings.Count(k, "/") == 3 && !strings.Contains(k, "/"+mustManifest(t, b).gen+"/") {
			t.Errorf("old part left: %s", k)
		}
	}
}

func mustManifest(t *testing.T, b *limitedStore) manifest {
	m, ok := parseManifest(b.m["sshkey/k1"])
	if !ok {
		t.Fatalf("manifest %q", b.m["sshkey/k1"])
	}
	return m
}

// A part missing or changed, or a damaged manifest, is detected.
func TestIncompleteKeyDetected(t *testing.T) {
	key := rsaPEM(t, 4096)
	for _, tc := range []struct {
		name   string
		damage func(b *limitedStore, m manifest)
		want   error
	}{
		{"part missing", func(b *limitedStore, m manifest) { delete(b.m, partKey("k1", m.gen, 1)) }, ErrIncomplete},
		{"part changed", func(b *limitedStore, m manifest) {
			k := partKey("k1", m.gen, 0)
			b.m[k] = "x" + b.m[k][1:]
		}, ErrIncomplete},
		{"part short", func(b *limitedStore, m manifest) {
			k := partKey("k1", m.gen, 0)
			b.m[k] = b.m[k][:10]
		}, ErrIncomplete},
		{"manifest damaged", func(b *limitedStore, m manifest) { b.m["sshkey/k1"] = "v1 x" }, ErrNotFound},
		{"manifest of too many parts", func(b *limitedStore, m manifest) { b.m["sshkey/k1"] = "v1 g 9999 " + strings.Repeat("0", 64) }, ErrNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newLimited()
			st := Store{b}
			if err := st.Put("k1", Secret{Key: key}); err != nil {
				t.Fatal(err)
			}
			tc.damage(b, mustManifest(t, b))
			if _, err := st.Get("k1"); !errors.Is(err, tc.want) {
				t.Errorf("Get: %v, want %v", err, tc.want)
			}
		})
	}
}

// Deleting removes the manifest first: a part that will not delete
// leaves a key that is not used.
func TestDeleteManifestFirst(t *testing.T) {
	b := newLimited()
	st := Store{b}
	if err := st.Put("k1", Secret{Key: rsaPEM(t, 4096)}); err != nil {
		t.Fatal(err)
	}
	b.failDelete = 2 // the first part
	if err := st.Delete("k1"); err == nil {
		t.Error("no error")
	}
	if _, err := st.Get("k1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get after a partial delete: %v", err)
	}
	if len(b.m) != 1 {
		t.Errorf("left %v: the other parts are deleted all the same", keys(b.m))
	}
}

// Without a credential store every call fails with ErrUnsupported, which
// the app tells the user.
func TestNoStore(t *testing.T) {
	b := newLimited()
	b.down = true
	st := Store{b}
	if err := st.Put("k1", Secret{Key: []byte("x")}); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Put: %v", err)
	}
	if _, err := st.Get("k1"); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Get: %v", err)
	}
	if err := st.Delete("k1"); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Delete: %v", err)
	}
}

// Errors never hold the key or the passphrase.
func TestErrorsHoldNoSecret(t *testing.T) {
	b := newLimited()
	b.limit = 10 // every part is refused, the store's error naming its size
	st := Store{b}
	key := []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nSECRETSECRET\n-----END OPENSSH PRIVATE KEY-----\n")
	err := st.Put("k1", Secret{Key: key, Passphrase: "hunter2"})
	if err == nil {
		t.Fatal("no error")
	}
	if strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "LS0t") {
		t.Errorf("error holds the secret: %v", err)
	}
}
