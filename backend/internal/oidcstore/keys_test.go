package oidcstore

import (
	"bytes"
	"crypto/rand"
	"crypto/x509"
	"testing"
)

func TestSealedKeyBoundToIssuerAndKeyID(t *testing.T) {
	const issuer = "https://portal.example"
	key := make([]byte, 32)
	rand.Read(key)
	if _, err := NewRotation(issuer, key[:16]); err == nil {
		t.Fatal("accepted a short wrapping key")
	}
	r, err := NewRotation(issuer, key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := openKey(r.aead, issuer, r.kid, r.sealed)
	if err != nil || !bytes.Equal(r.public, x509.MarshalPKCS1PublicKey(&private.PublicKey)) {
		t.Fatal("could not restore matching signing and verification keys")
	}
	if _, err := x509.ParsePKCS1PrivateKey(r.sealed); err == nil {
		t.Fatal("stored signing key was not encrypted")
	}
	if _, err := openKey(r.aead, "https://other.example", r.kid, r.sealed); err == nil {
		t.Fatal("accepted ciphertext from another issuer")
	}
	if _, err := openKey(r.aead, issuer, "other", r.sealed); err == nil {
		t.Fatal("accepted ciphertext from another key")
	}
	key[0] ^= 1
	wrong, err := wrappingCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := openKey(wrong, issuer, r.kid, r.sealed); err == nil {
		t.Fatal("unsealed signing key with incorrect wrapping key")
	}
	r.sealed[len(r.sealed)-1] ^= 1
	if _, err := openKey(r.aead, issuer, r.kid, r.sealed); err == nil {
		t.Fatal("accepted tampered ciphertext")
	}
}
