package sshtest

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"testing"

	"golang.org/x/crypto/ssh"
)

// KeySpec is a private key for a test to make: its algorithm ("rsa",
// "ecdsa", "ed25519"), its length (RSA bits, or the ECDSA curve's: 256,
// 384, 521), its passphrase, "" for none, and whether it is written as a
// legacy PEM key (PKCS #1 or SEC 1, encrypted the old OpenSSL way when it
// has a passphrase) rather than in OpenSSH's format.
type KeySpec struct {
	Kind       string
	Bits       int
	Passphrase string
	LegacyPEM  bool
}

// NewKey makes the private key spec says, in memory, and returns its
// file's content and its public key. Tests make their keys: none is
// committed.
func NewKey(t testing.TB, spec KeySpec) ([]byte, ssh.PublicKey) {
	t.Helper()
	var priv crypto.Signer
	var err error
	switch spec.Kind {
	case "rsa":
		priv, err = rsa.GenerateKey(rand.Reader, spec.Bits)
	case "ecdsa":
		curve := map[int]elliptic.Curve{256: elliptic.P256(), 384: elliptic.P384(), 521: elliptic.P521()}[spec.Bits]
		priv, err = ecdsa.GenerateKey(curve, rand.Reader)
	case "ed25519":
		_, priv, err = ed25519.GenerateKey(rand.Reader)
	default:
		t.Fatalf("no key kind %q", spec.Kind)
	}
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	var block *pem.Block
	switch {
	case spec.LegacyPEM:
		block = legacyBlock(t, priv)
		if spec.Passphrase != "" {
			//lint:ignore SA1019 the old format is what some users have
			block, err = x509.EncryptPEMBlock(rand.Reader, block.Type, block.Bytes, []byte(spec.Passphrase), x509.PEMCipherAES256) //nolint:staticcheck
		}
	case spec.Passphrase != "":
		block, err = ssh.MarshalPrivateKeyWithPassphrase(priv, "test", []byte(spec.Passphrase))
	default:
		block, err = ssh.MarshalPrivateKey(priv, "test")
	}
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(block), signer.PublicKey()
}

func legacyBlock(t testing.TB, priv crypto.Signer) *pem.Block {
	t.Helper()
	switch k := priv.(type) {
	case *rsa.PrivateKey:
		return &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}
	case *ecdsa.PrivateKey:
		b, err := x509.MarshalECPrivateKey(k)
		if err != nil {
			t.Fatal(err)
		}
		return &pem.Block{Type: "EC PRIVATE KEY", Bytes: b}
	}
	b, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return &pem.Block{Type: "PRIVATE KEY", Bytes: b}
}
