package protocol

import (
	"crypto/sha256"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// Reference evidence requires the closed JSON grammar. The streaming
// contract also checks the same response ID from creation to completion.
func (p Protocol) validReferenceContract() bool {
	prefix := p.Response.ReferencePrefix
	if prefix == "" {
		return p.Request.Continuation == nil
	}
	if !contract.ID(prefix) || len(prefix) > 32 || !strings.HasSuffix(prefix, "_") {
		return false
	}
	if c := p.Request.Continuation; c != nil {
		return c.valid(p)
	}
	if p.Response.Functions == nil {
		return false
	}
	s := p.Stream
	return s == nil || s.Order != nil && s.Interruptions != nil && s.Interruptions.ID == p.Response.Functions.ID
}

func (r ResponseSpec) validResponseID(id string) bool {
	return contract.ID(id) && strings.HasPrefix(id, r.ReferencePrefix) && len(id) > len(r.ReferencePrefix)
}

func (r ResponseSpec) distinctReference(item object, id string) bool {
	return r.ReferencePrefix == "" || stringValue(item[r.Functions.ID]) != id && stringValue(item[r.Functions.CallID]) != id
}

func referenceDigest(id string) [32]byte {
	return sha256.Sum256([]byte("response-reference/v1\x00" + id))
}

// ReferenceDigest is zero unless the protocol opted in and the entire
// response passed validation. It conveys no delivery or billing authority.
func (r Result) ReferenceDigest() [32]byte { return r.reference }
