// AGPL-3.0-only with the additional permission in /PLUGIN-EXCEPTION.md.

// Package contract provides wire-level identifiers and strict, bounded input.
// Provider fields and business decisions belong to their respective packages.
package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"os"
	"regexp"
)

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,95}$`)

func ID(value string) bool { return identifier.MatchString(value) }

func Digest(b []byte) string {
	hash := sha256.Sum256(b)
	return hex.EncodeToString(hash[:])
}

func Decode(data []byte, out any) error {
	return json.Unmarshal(data, out, json.RejectUnknownMembers(true))
}

var ErrLimit = errors.New("size limit exceeded")

func Read(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, ErrLimit
	}
	return b, nil
}

func File(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return Read(f, limit)
}
