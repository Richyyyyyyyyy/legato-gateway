package site

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"strconv"
	"time"
)

// Locks are local operator approvals. A digest is mandatory. A publisher's
// detached signature can additionally authenticate the exact archive bytes.
type Lock struct {
	File      string `json:"file"`
	Digest    string `json:"sha256"`
	Publisher string `json:"publisher_key,omitempty"`
	Signature string `json:"signature,omitempty"`
}

func (l Lock) verifyPublisher(archive []byte) error {
	if l.Publisher == "" && l.Signature == "" {
		return nil
	}
	key, err := hex.DecodeString(l.Publisher)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return errors.New("invalid publisher public key")
	}
	signature, err := hex.DecodeString(l.Signature)
	if err != nil || !ed25519.Verify(key, archive, signature) {
		return errors.New("invalid archive signature")
	}
	return nil
}

func (r *Runtime) setFloor(value string) error {
	if value == "" {
		return nil
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < 1 {
		return errors.New("LEGATO_MIN_REVISION must be a positive integer")
	}
	r.minimum = n
	return nil
}

// The external floor survives a database restore. Restoring an old snapshot
// must not manufacture publication history by repeatedly running apply.
func (r *Runtime) validAt(revision int64) bool {
	return revision >= r.minimum && r.WithinWindow()
}

func (r *Runtime) WithinWindow() bool {
	return r.validUntil.IsZero() || time.Now().Before(r.validUntil)
}

func (r *Runtime) ApprovalExpiry() *time.Time {
	if r.validUntil.IsZero() {
		return nil
	}
	t := r.validUntil
	return &t
}
