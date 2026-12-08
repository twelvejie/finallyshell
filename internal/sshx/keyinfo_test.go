package sshx

import (
	"crypto/x509"
	"errors"
	"strconv"
	"strings"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/internal/sshtest"

	"golang.org/x/crypto/ssh"
)

// InspectKey tells the type, length and fingerprint of RSA, ECDSA and
// Ed25519 keys, in OpenSSH's format and legacy PEM, with and without a
// passphrase, and refuses a wrong passphrase, public keys and other files.
func TestInspectKey(t *testing.T) {
	for _, tc := range []struct {
		spec     sshtest.KeySpec
		typ      string
		bits     int
		blindFP  bool // no fingerprint before the passphrase
		wantBits int  // before the passphrase
	}{
		{spec: sshtest.KeySpec{Kind: "rsa", Bits: 2048}, typ: "RSA", bits: 2048},
		{spec: sshtest.KeySpec{Kind: "rsa", Bits: 4096, Passphrase: "p4ss"}, typ: "RSA", bits: 4096, wantBits: 4096},
		{spec: sshtest.KeySpec{Kind: "ecdsa", Bits: 256}, typ: "ECDSA", bits: 256},
		{spec: sshtest.KeySpec{Kind: "ecdsa", Bits: 384, Passphrase: "p4ss"}, typ: "ECDSA", bits: 384, wantBits: 384},
		{spec: sshtest.KeySpec{Kind: "ecdsa", Bits: 521}, typ: "ECDSA", bits: 521},
		{spec: sshtest.KeySpec{Kind: "ed25519"}, typ: "ED25519", bits: 256},
		{spec: sshtest.KeySpec{Kind: "ed25519", Passphrase: "p4ss"}, typ: "ED25519", bits: 256, wantBits: 256},
		{spec: sshtest.KeySpec{Kind: "rsa", Bits: 2048, LegacyPEM: true}, typ: "RSA", bits: 2048},
		{spec: sshtest.KeySpec{Kind: "rsa", Bits: 2048, LegacyPEM: true, Passphrase: "p4ss"}, typ: "RSA", bits: 2048, blindFP: true},
		{spec: sshtest.KeySpec{Kind: "ecdsa", Bits: 256, LegacyPEM: true, Passphrase: "p4ss"}, typ: "ECDSA", bits: 256, blindFP: true},
	} {
		name := tc.spec.Kind + strconv.Itoa(tc.spec.Bits)
		if tc.spec.LegacyPEM {
			name += "-pem"
		}
		if tc.spec.Passphrase != "" {
			name += "-encrypted"
		}
		t.Run(name, func(t *testing.T) {
			data, pub := sshtest.NewKey(t, tc.spec)
			fp := ssh.FingerprintSHA256(pub)
			info, err := InspectKey(data, "")
			if tc.spec.Passphrase == "" {
				if err != nil || info != (KeyInfo{Type: tc.typ, Bits: tc.bits, Fingerprint: fp}) {
					t.Fatalf("%+v, %v", info, err)
				}
				return
			}
			if !errors.Is(err, ErrNeedPassphrase) || !info.Encrypted || info.Type != tc.typ || info.Bits != tc.wantBits {
				t.Fatalf("without the passphrase: %+v, %v", info, err)
			}
			if tc.blindFP != (info.Fingerprint == "") || !tc.blindFP && info.Fingerprint != fp {
				t.Errorf("fingerprint before the passphrase %q", info.Fingerprint)
			}
			if _, err := InspectKey(data, "wrong"); !errors.Is(err, x509.IncorrectPasswordError) {
				t.Errorf("wrong passphrase: %v", err)
			}
			info, err = InspectKey(data, tc.spec.Passphrase)
			if err != nil || info != (KeyInfo{Type: tc.typ, Bits: tc.bits, Fingerprint: fp, Encrypted: true}) {
				t.Fatalf("with the passphrase: %+v, %v", info, err)
			}
		})
	}
}

func TestInspectKeyRefuses(t *testing.T) {
	_, pub := sshtest.NewKey(t, sshtest.KeySpec{Kind: "ed25519"})
	authorized := ssh.MarshalAuthorizedKey(pub)
	for name, tc := range map[string]struct {
		data []byte
		want error
	}{
		"authorized_keys line": {authorized, ErrPublicKey},
		"wire public key":      {pub.Marshal(), ErrPublicKey},
		"PEM public key":       {[]byte("-----BEGIN PUBLIC KEY-----\nMCowBQYDK2VwAyEA\n-----END PUBLIC KEY-----\n"), ErrPublicKey},
		"certificate":          {[]byte("-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n"), ErrPublicKey},
		"text":                 {[]byte("hello, world\n"), ErrNotPrivateKey},
		"empty":                {nil, ErrNotPrivateKey},
		"PuTTY":                {[]byte("PuTTY-User-Key-File-3: ssh-ed25519\nEncryption: none\n"), ErrNotPrivateKey},
	} {
		if _, err := InspectKey(tc.data, ""); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

// A host using a key of the key manager logs in with the key Dial is
// given, without any file, through a jump host that uses one too; with
// none it says this device does not have it.
func TestDialManagedKey(t *testing.T) {
	j, target := sshtest.Start(t), sshtest.Start(t)
	jumpKey, jumpPub := sshtest.NewKey(t, sshtest.KeySpec{Kind: "ecdsa", Bits: 256})
	hostKey, hostPub := sshtest.NewKey(t, sshtest.KeySpec{Kind: "rsa", Bits: 2048, Passphrase: "pp"})
	j.AcceptKey(jumpPub)
	target.AcceptKey(hostPub)
	var asked []string
	opts := testOptions(t, "", &asked)
	opts.Key, opts.Passphrase = hostKey, "pp"
	jh := &config.Host{ID: "j", Name: "jump-1", Addr: j.Host, Port: j.Port, User: "hop", Auth: config.AuthKey, KeyID: "kj", KeyPath: "/nonexistent"}
	jopts := testOptions(t, "", &asked)
	jopts.KnownHosts, jopts.Key = opts.KnownHosts, jumpKey
	opts.Jump = &Hop{Host: jh, Options: jopts}
	h := &config.Host{ID: "t", Addr: target.Host, Port: target.Port, User: "u", Auth: config.AuthKey, KeyID: "kt",
		Proxy: &config.ProxyConfig{Kind: config.ProxyJump, JumpHost: "j"}}
	client, err := Dial(h, opts)
	if err != nil {
		t.Fatal(err)
	}
	client.Close()
	waitFor(t, "the key logins", func() bool { return len(j.KeyLogins()) == 1 && len(target.KeyLogins()) == 1 })
	if j.KeyLogins()[0] != ssh.FingerprintSHA256(jumpPub) || target.KeyLogins()[0] != ssh.FingerprintSHA256(hostPub) {
		t.Errorf("logged in with %v and %v", j.KeyLogins(), target.KeyLogins())
	}

	opts.Key = nil
	if _, err := Dial(h, opts); !errors.Is(err, ErrKeyMissing) {
		t.Errorf("no key: %v", err)
	}
	opts.Key, opts.Jump.Options.Key = hostKey, nil
	_, err = Dial(h, opts)
	var hop *HopError
	if !errors.As(err, &hop) || hop.JumpHost != "jump-1" || !errors.Is(err, ErrKeyMissing) {
		t.Errorf("no key for the jump host: %v", err)
	}
	if err != nil && strings.Contains(err.Error(), "PRIVATE KEY") {
		t.Errorf("the error holds the key: %v", err)
	}
}
