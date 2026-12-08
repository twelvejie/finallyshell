// Package keystore keeps the key manager's private keys, each with its
// passphrase, in the system's credential store, whose entries are small:
// MyGo's Secrets takes at most mygo.MaxSecretSize (2,560) bytes in an
// entry on every platform, the most Windows' Credential Manager keeps,
// less than an RSA 4096 key in PEM. A key is split over as many entries
// as it needs, and an entry written last, its manifest, says how many
// there are and what they hold: a key whose writing stopped half way has
// no manifest, or one that does not match its parts, and is never used.
//
// The layout, for the key with the ID id:
//
//	sshkey/<id>              the manifest: "v1 <gen> <parts> <sha256 of the payload, hex>"
//	sshkey/<id>/<gen>/<n>    part n of the payload, n from 0, at most ChunkSize bytes
//
// The payload is JSON: {"key": <the key file's bytes, base64>, "passphrase": "…"}.
// gen is random for each write, so that replacing a key's content writes
// new parts beside the old ones, then switches the manifest to them in
// one write, then deletes the old: a failure on the way leaves the old
// key whole.
package keystore

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Backend is the credential store, as the app's Platform has it: Get
// returns ok false for a key without a secret, Delete of one is no error.
type Backend interface {
	SecretGet(key string) (value string, ok bool, err error)
	SecretSet(key, value string) error
	SecretDelete(key string) error
}

// ChunkSize is the most a part holds, in bytes: under the 2,560 of an
// entry, for room to spare.
const ChunkSize = 2048

// maxParts bounds what a manifest may claim, against a damaged one: 64
// parts are 128 KiB, far more than any key file.
const maxParts = 64

// Errors of Get.
var (
	// ErrNotFound is a key the store does not have.
	ErrNotFound = errors.New("the key is not in the credential store")
	// ErrIncomplete is a key whose parts are missing or do not match
	// its manifest, as when writing it stopped half way.
	ErrIncomplete = errors.New("the key in the credential store is incomplete")
)

// Secret is what the store keeps of a key: the key file's content and
// its passphrase, "" for none.
type Secret struct {
	Key        []byte `json:"key"`
	Passphrase string `json:"passphrase,omitempty"`
}

// Wipe zeroes the key's bytes, once they are not needed. The passphrase,
// a string, cannot be.
func (s *Secret) Wipe() {
	clear(s.Key)
	s.Key, s.Passphrase = nil, ""
}

// Store keeps keys in a Backend. Its methods block on the backend: call
// them off the UI thread, one at a time.
type Store struct{ B Backend }

func manifestKey(id string) string { return "sshkey/" + id }

func partKey(id, gen string, n int) string {
	return "sshkey/" + id + "/" + gen + "/" + strconv.Itoa(n)
}

// manifest is a parsed manifest entry.
type manifest struct {
	gen   string
	parts int
	sum   []byte
}

func (m manifest) String() string {
	return "v1 " + m.gen + " " + strconv.Itoa(m.parts) + " " + hex.EncodeToString(m.sum)
}

func parseManifest(s string) (manifest, bool) {
	f := strings.Fields(s)
	if len(f) != 4 || f[0] != "v1" || f[1] == "" {
		return manifest{}, false
	}
	n, err := strconv.Atoi(f[2])
	if err != nil || n < 1 || n > maxParts {
		return manifest{}, false
	}
	sum, err := hex.DecodeString(f[3])
	if err != nil || len(sum) != sha256.Size {
		return manifest{}, false
	}
	return manifest{f[1], n, sum}, true
}

func newGen() string {
	var b [4]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Put stores s as the key id, replacing what the store had for it once
// every part is written. On an error the store has what it had before:
// the parts written are deleted, as far as the store lets them be.
func (st Store) Put(id string, s Secret) error {
	payload, err := json.Marshal(s)
	if err != nil {
		return err
	}
	defer clear(payload)
	old, hadOld, err := st.manifest(id)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(payload)
	m := manifest{gen: newGen(), sum: sum[:]}
	for hadOld && m.gen == old.gen {
		m.gen = newGen()
	}
	m.parts = (len(payload) + ChunkSize - 1) / ChunkSize
	if m.parts > maxParts {
		return fmt.Errorf("the key is too large: %d bytes", len(payload))
	}
	for n := range m.parts {
		part := payload[n*ChunkSize : min((n+1)*ChunkSize, len(payload))]
		if err := st.B.SecretSet(partKey(id, m.gen, n), string(part)); err != nil {
			st.deleteParts(id, m.gen, n)
			return err
		}
	}
	if err := st.B.SecretSet(manifestKey(id), m.String()); err != nil {
		st.deleteParts(id, m.gen, m.parts)
		return err
	}
	if hadOld {
		st.deleteParts(id, old.gen, old.parts)
	}
	return nil
}

// Get returns the key id: ErrNotFound when the store has none,
// ErrIncomplete when its parts are missing or do not match.
func (st Store) Get(id string) (Secret, error) {
	m, ok, err := st.manifest(id)
	if err != nil {
		return Secret{}, err
	}
	if !ok {
		return Secret{}, ErrNotFound
	}
	var payload []byte
	defer func() { clear(payload) }()
	for n := range m.parts {
		v, ok, err := st.B.SecretGet(partKey(id, m.gen, n))
		if err != nil {
			return Secret{}, err
		}
		if !ok || len(v) > ChunkSize || n < m.parts-1 && len(v) != ChunkSize {
			return Secret{}, ErrIncomplete
		}
		payload = append(payload, v...)
	}
	sum := sha256.Sum256(payload)
	if subtle.ConstantTimeCompare(sum[:], m.sum) != 1 {
		return Secret{}, ErrIncomplete
	}
	var s Secret
	if err := json.Unmarshal(payload, &s); err != nil || len(s.Key) == 0 {
		s.Wipe()
		return Secret{}, ErrIncomplete
	}
	return s, nil
}

// Delete removes the key id, its manifest first, so that what is left
// if deleting a part fails is never used; deleting a key the store does
// not have is no error.
func (st Store) Delete(id string) error {
	m, ok, err := st.manifest(id)
	if err != nil {
		return err
	}
	if err := st.B.SecretDelete(manifestKey(id)); err != nil {
		return err
	}
	if ok {
		return st.deleteParts(id, m.gen, m.parts)
	}
	return nil
}

// manifest reads the manifest of id; ok is false for none, or one that
// cannot be read, which is as good as none.
func (st Store) manifest(id string) (manifest, bool, error) {
	v, ok, err := st.B.SecretGet(manifestKey(id))
	if err != nil || !ok {
		return manifest{}, false, err
	}
	m, ok := parseManifest(v)
	return m, ok, nil
}

// deleteParts deletes the first n parts of generation gen of id, all of
// them even when one fails, and returns the first error.
func (st Store) deleteParts(id, gen string, n int) error {
	var first error
	for i := range n {
		if err := st.B.SecretDelete(partKey(id, gen, i)); err != nil && first == nil {
			first = err
		}
	}
	return first
}
