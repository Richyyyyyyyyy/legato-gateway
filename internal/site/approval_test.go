package site

import (
	"crypto/ed25519"
	"encoding/hex"
	"testing"
	"time"
)

func TestPinnedPublisher(t *testing.T) {
	key, secret, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("fixture bytes")
	l := Lock{Publisher: hex.EncodeToString(key), Signature: hex.EncodeToString(ed25519.Sign(secret, body))}
	if err = l.verifyPublisher(body); err != nil {
		t.Fatal(err)
	}
	if l.verifyPublisher(append(body, '!')) == nil {
		t.Fatal("modified archive accepted")
	}
	other, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	l.Publisher = hex.EncodeToString(other)
	if l.verifyPublisher(body) == nil {
		t.Fatal("wrong signing key")
	}
	l.Publisher = ""
	if l.verifyPublisher(body) == nil {
		t.Fatal("missing key")
	}
}

func TestExternalFloorAndExpiry(t *testing.T) {
	r := new(Runtime)
	if r.setFloor("5") != nil || r.validAt(4) || !r.validAt(5) {
		t.Fatal("revision floor not applied")
	}
	r.validUntil = time.Now().Add(-time.Minute)
	if r.validAt(6) {
		t.Fatal("expired grant accepted")
	}
}
