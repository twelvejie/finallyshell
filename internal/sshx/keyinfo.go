package sshx

import (
	"bytes"
	//lint:ignore SA1019 to tell the length of an old DSA key
	"crypto/dsa"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"strings"

	"golang.org/x/crypto/ssh"
)

// Errors of InspectKey, besides ErrNeedPassphrase and
// x509.IncorrectPasswordError for a passphrase missing or wrong.
var (
	// ErrPublicKey is a public key, or a certificate, where a private
	// key was wanted.
	ErrPublicKey = errors.New("this is a public key, not a private key")
	// ErrNotPrivateKey is a file that is no private key the app can
	// read.
	ErrNotPrivateKey = errors.New("not a private key")
	// ErrKeyMissing is a host whose key of the key manager is not on
	// this device: Dial got no key for it.
	ErrKeyMissing = errors.New("this computer does not have the private key")
)

// KeyInfo is what InspectKey tells of a private key, none of it secret.
type KeyInfo struct {
	// Type is the algorithm, as the key manager lists it: RSA, ECDSA,
	// ED25519, DSA, or the SSH name of another.
	Type string
	// Bits is the key's length, 0 where it is not known: an encrypted
	// PEM key's, before its passphrase is given.
	Bits int
	// Fingerprint is the SHA256 fingerprint of the public key, ""
	// where it is not known, as Bits.
	Fingerprint string
	// Encrypted says the key needs a passphrase.
	Encrypted bool
}

// InspectKey reads the private key in data, as logging in with it does:
// OpenSSH and PEM keys (RSA, ECDSA, Ed25519, DSA), with or without a
// passphrase. With an empty passphrase, an encrypted key fails with
// ErrNeedPassphrase and what can be told without it; with a wrong one,
// with x509.IncorrectPasswordError. Its errors never hold the key.
func InspectKey(data []byte, passphrase string) (KeyInfo, error) {
	signer, err := ssh.ParsePrivateKey(data)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		info := KeyInfo{Encrypted: true}
		if missing.PublicKey != nil {
			info.Type, info.Bits = keyType(missing.PublicKey)
			info.Fingerprint = ssh.FingerprintSHA256(missing.PublicKey)
		} else {
			info.Type = pemKeyType(data)
		}
		if passphrase == "" {
			return info, ErrNeedPassphrase
		}
		signer, err = ssh.ParsePrivateKeyWithPassphrase(data, []byte(passphrase))
		if err != nil {
			return info, passphraseError(err, missing.PublicKey == nil)
		}
		info.Type, info.Bits = keyType(signer.PublicKey())
		info.Fingerprint = ssh.FingerprintSHA256(signer.PublicKey())
		return info, nil
	}
	if err != nil {
		if isPublicKey(data) {
			return KeyInfo{}, ErrPublicKey
		}
		return KeyInfo{}, ErrNotPrivateKey
	}
	info := KeyInfo{Fingerprint: ssh.FingerprintSHA256(signer.PublicKey())}
	info.Type, info.Bits = keyType(signer.PublicKey())
	return info, nil
}

// passphraseError is the error of parsing an encrypted key with a
// passphrase: a legacy PEM key decrypted with a wrong one may decrypt to
// garbage instead of failing its padding check, which is the same
// mistake to the user.
func passphraseError(err error, legacyPEM bool) error {
	if errors.Is(err, x509.IncorrectPasswordError) || legacyPEM {
		return x509.IncorrectPasswordError
	}
	return &KeyFileError{Parse: true, Err: err}
}

// keyType names the algorithm of pub and its length.
func keyType(pub ssh.PublicKey) (string, int) {
	cp, ok := pub.(ssh.CryptoPublicKey)
	if !ok {
		return pub.Type(), 0
	}
	switch k := cp.CryptoPublicKey().(type) {
	case *rsa.PublicKey:
		return "RSA", k.N.BitLen()
	case *ecdsa.PublicKey:
		return "ECDSA", k.Curve.Params().BitSize
	case ed25519.PublicKey:
		return "ED25519", 256
	case *dsa.PublicKey:
		return "DSA", k.P.BitLen()
	}
	return pub.Type(), 0
}

// pemKeyType is the algorithm a PEM block's type names, for an
// encrypted key whose public half is not readable without the passphrase.
func pemKeyType(data []byte) string {
	block, _ := pem.Decode(data)
	if block == nil {
		return ""
	}
	switch block.Type {
	case "RSA PRIVATE KEY":
		return "RSA"
	case "EC PRIVATE KEY":
		return "ECDSA"
	case "DSA PRIVATE KEY":
		return "DSA"
	}
	return ""
}

// isPublicKey tells whether data is a public key or a certificate: an
// authorized_keys line, an RFC 4716 or PEM public key, or an X.509
// certificate.
func isPublicKey(data []byte) bool {
	if _, _, _, _, err := ssh.ParseAuthorizedKey(data); err == nil {
		return true
	}
	if _, err := ssh.ParsePublicKey(data); err == nil {
		return true
	}
	text := string(bytes.TrimSpace(data))
	return strings.HasPrefix(text, "---- BEGIN SSH2 PUBLIC KEY ----") ||
		strings.HasPrefix(text, "-----BEGIN PUBLIC KEY-----") ||
		strings.HasPrefix(text, "-----BEGIN RSA PUBLIC KEY-----") ||
		strings.HasPrefix(text, "-----BEGIN CERTIFICATE-----")
}
