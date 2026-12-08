package app

// The key manager's keys (keymanager.go is its window, keyimport.go its
// Import and Edit dialog): what the app knows of them is keys.json
// (config.KeyRing), and each key with its passphrase is in the system's
// credential store (internal/keystore), read and written on the secret
// queue (secrets.go), never on the UI thread. Hosts refer to a key by its
// ID and fingerprint (config.Host.KeyID, KeyFingerprint); connecting
// reads the keys the hosts on the way use as the session's goroutine
// starts (keyLoader).

import (
	"context"
	"errors"

	"finallyshell/internal/config"
	"finallyshell/internal/keystore"
	"finallyshell/internal/sshx"
	"finallyshell/locales"
)

// keyStore is the credential store of the keys. Its calls block: they
// run on the secret queue.
func (a *App) keyStore() keystore.Store { return keystore.Store{B: a.plat} }

// keyUsers are the hosts, not deleted, that log in with k.
func (a *App) keyUsers(k *config.SSHKey) []*config.Host {
	var out []*config.Host
	for _, h := range a.hosts.Live() {
		if a.keys.Resolve(h) == k {
			out = append(out, h)
		}
	}
	return out
}

// keyMissing tells whether h logs in with a key of the key manager that
// this device does not have: deleted, or never imported here, as on a
// device h was synced to.
func (a *App) keyMissing(h *config.Host) bool {
	return h.UsesManagedKey() && a.keys.Resolve(h) == nil
}

// MissingKeyError is a host on the way, h or a jump host, whose key of
// the key manager this device does not have.
type MissingKeyError struct {
	Host string // its title
}

func (e *MissingKeyError) Error() string { return "no private key for " + e.Host }
func (e *MissingKeyError) Unwrap() error { return sshx.ErrKeyMissing }

// KeyStoreError is a key the credential store could not give: the
// store missing, or the user denying access.
type KeyStoreError struct {
	Name string // the key's
	Err  error
}

func (e *KeyStoreError) Error() string { return "private key " + e.Name + ": " + e.Err.Error() }
func (e *KeyStoreError) Unwrap() error { return e.Err }

// keySecrets are the keys of the hosts on the way, by host ID.
type keySecrets map[string]keystore.Secret

// wipe zeroes every key's bytes.
func (ks keySecrets) wipe() {
	for id, s := range ks {
		s.Wipe()
		delete(ks, id)
	}
}

// fill gives opts, and those of its jump hosts, the key of their host.
func (ks keySecrets) fill(h *config.Host, opts *sshx.Options) {
	set := func(id string, o *sshx.Options) {
		if s, ok := ks[id]; ok {
			o.Key, o.Passphrase = s.Key, s.Passphrase
		}
	}
	set(h.ID, opts)
	for hop := opts.Jump; hop != nil; hop = hop.Options.Jump {
		set(hop.Host.ID, &hop.Options)
	}
}

// keyLoader starts reading, on the secret queue, the keys of the key
// manager that h and its jump hosts log in with, and returns what the
// session's goroutine calls to wait for them: nil when none uses one. It
// fails at once, reading nothing, when this device lacks one of them.
func (a *App) keyLoader(h *config.Host) (func(ctx context.Context) (keySecrets, error), error) {
	hosts := []*config.Host{h}
	if jumps, err := a.hosts.JumpHosts(h); err == nil {
		hosts = append(hosts, jumps...)
	}
	type need struct {
		hostID string
		key    config.SSHKey
	}
	var needs []need
	for _, x := range hosts {
		if !x.UsesManagedKey() {
			continue
		}
		k := a.keys.Resolve(x)
		if k == nil {
			return nil, &MissingKeyError{Host: x.Title()}
		}
		needs = append(needs, need{x.ID, *k})
	}
	if len(needs) == 0 {
		return nil, nil
	}
	type result struct {
		keys keySecrets
		err  error
	}
	ch := make(chan result, 1)
	store := a.keyStore()
	a.secrets.queue.do(func() {
		keys := keySecrets{}
		for _, n := range needs {
			s, err := store.Get(n.key.ID)
			switch {
			case errors.Is(err, keystore.ErrNotFound), errors.Is(err, keystore.ErrIncomplete):
				keys.wipe()
				ch <- result{err: &MissingKeyError{Host: hostTitle(hosts, n.hostID)}}
				return
			case err != nil:
				keys.wipe()
				a.post(func() { a.noteStore(err) })
				ch <- result{err: &KeyStoreError{Name: n.key.Name, Err: err}}
				return
			}
			keys[n.hostID] = s
		}
		ch <- result{keys: keys}
	})
	return func(ctx context.Context) (keySecrets, error) {
		select {
		case r := <-ch:
			return r.keys, r.err
		case <-ctx.Done():
			go func() {
				if r := <-ch; r.keys != nil {
					r.keys.wipe()
				}
			}()
			return nil, ctx.Err()
		}
	}, nil
}

func hostTitle(hosts []*config.Host, id string) string {
	for _, h := range hosts {
		if h.ID == id {
			return h.Title()
		}
	}
	return id
}

// describeKeyError says a key error of connecting in the language shown;
// ok is false for an error of another kind.
func describeKeyError(err error) (string, bool) {
	var missing *MissingKeyError
	var store *KeyStoreError
	switch {
	case errors.As(err, &missing):
		return locales.ErrKeyNotHere(missing.Host), true
	case errors.As(err, &store):
		if errors.Is(store.Err, errors.ErrUnsupported) {
			return locales.ErrKeyStoreUnavailable(store.Name, storeName()), true
		}
		return locales.ErrKeyStoreRead(store.Name, store.Err.Error()), true
	case errors.Is(err, sshx.ErrKeyMissing):
		return locales.ErrKeyNotHereAny(), true
	}
	return "", false
}

// putKey stores s as the key id on the secret queue, wiping it after,
// and calls done on the UI thread with the error.
func (a *App) putKey(id string, s keystore.Secret, done func(error)) {
	store := a.keyStore()
	a.secrets.queue.do(func() {
		err := store.Put(id, s)
		s.Wipe()
		a.post(func() {
			a.noteStore(err)
			done(err)
		})
	})
}

// replaceKeySecret stores s as the key id on the secret queue, wiping
// it after, and calls done on the UI thread with the error and, with
// keepOld, what the store held for id before, for restoreKeySecret to put
// back: nil when it held nothing whole. done owns old, and wipes it.
func (a *App) replaceKeySecret(id string, s keystore.Secret, keepOld bool, done func(old *keystore.Secret, err error)) {
	store := a.keyStore()
	a.secrets.queue.do(func() {
		var old *keystore.Secret
		var err error
		if keepOld {
			var o keystore.Secret
			switch o, err = store.Get(id); {
			case err == nil:
				old = &o
			case errors.Is(err, keystore.ErrNotFound), errors.Is(err, keystore.ErrIncomplete):
				err = nil
			}
		}
		if err == nil {
			err = store.Put(id, s)
		}
		s.Wipe()
		if err != nil && old != nil {
			old.Wipe()
			old = nil
		}
		a.post(func() {
			a.noteStore(err)
			done(old, err)
		})
	})
}

// restoreKeySecret puts old back as the key id, after a replace that
// could not be kept, or deletes it when old is nil; then calls done on
// the UI thread with the error.
func (a *App) restoreKeySecret(id string, old *keystore.Secret, done func(error)) {
	if old == nil {
		a.deleteKeySecret(id, done)
		return
	}
	a.putKey(id, *old, done)
}

// deleteKeySecret deletes the key id from the store on the secret queue,
// and calls done on the UI thread with the error.
func (a *App) deleteKeySecret(id string, done func(error)) {
	store := a.keyStore()
	a.secrets.queue.do(func() {
		err := store.Delete(id)
		a.post(func() {
			a.noteStore(err)
			done(err)
		})
	})
}

// saveKeyRing writes keys.json.
func (a *App) saveKeyRing() error { return a.saveKeys(a.keys) }
