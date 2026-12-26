// AGPL-3.0-only with the additional permission in /PLUGIN-EXCEPTION.md.

// Package bundle verifies offline, data-only protocol and connector pairs.
// Local approval pins the complete archive. Neither section can name a host,
// executable, environment variable or file to load.
package bundle

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/protocol"
)

const MaxSize = 128 << 10
const Format = "legato/v1"

type Identity struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Author  string `json:"author"`
	License string `json:"license"`
}

type Protocol struct {
	Identity
	Spec protocol.Protocol `json:"spec"`
}
type Connector struct {
	Identity
	Spec protocol.Connector `json:"spec"`
}

type Archive struct {
	Format          string    `json:"format"`
	Protocol        Protocol  `json:"protocol"`
	ProtocolDigest  string    `json:"protocol_sha256"`
	Connector       Connector `json:"connector"`
	ConnectorDigest string    `json:"connector_sha256"`
}

type Artifact struct {
	Kind string
	Identity
	Digest string
}

func (a Archive) Artifacts() []Artifact {
	return []Artifact{{"protocol", a.Protocol.Identity, a.ProtocolDigest}, {"connector", a.Connector.Identity, a.ConnectorDigest}}
}

var version = regexp.MustCompile(`^(0|[1-9][0-9]{0,7})\.(0|[1-9][0-9]{0,7})\.(0|[1-9][0-9]{0,7})$`)

func (id Identity) valid() bool {
	return contract.ID(id.Name) && version.MatchString(id.Version) && contract.ID(id.Author) && contract.ID(id.License)
}

func Pack(p Protocol, c Connector) ([]byte, error) {
	a, err := assemble(p, c)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(a, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	if len(b)+1 > MaxSize {
		return nil, contract.ErrLimit
	}
	return append(b, '\n'), nil
}

func assemble(p Protocol, c Connector) (Archive, error) {
	if !p.valid() || !c.valid() {
		return Archive{}, errors.New("protocol and connector require name, version, author and license")
	}
	if err := p.Spec.Validate(); err != nil {
		return Archive{}, fmt.Errorf("protocol %s: %w", p.Name, err)
	}
	if err := c.Spec.Validate(p.Spec); err != nil {
		return Archive{}, fmt.Errorf("connector %s: %w", c.Name, err)
	}
	pb, err := json.Marshal(p, json.Deterministic(true))
	if err != nil {
		return Archive{}, err
	}
	cb, err := json.Marshal(c, json.Deterministic(true))
	if err != nil {
		return Archive{}, err
	}
	// A connector version is also bound to the protocol it was tested against.
	pd := contract.Digest(pb)
	return Archive{Format, p, pd, c, contract.Digest(append([]byte(pd), cb...))}, nil
}

func Verify(b []byte, pin string) (Archive, error) {
	if len(b) > MaxSize {
		return Archive{}, contract.ErrLimit
	}
	if contract.Digest(b) != pin {
		return Archive{}, errors.New("archive digest differs from the approved pin")
	}
	var a Archive
	if err := contract.Decode(b, &a); err != nil {
		return Archive{}, fmt.Errorf("archive: %w", err)
	}
	if a.Format != Format {
		return Archive{}, errors.New("unsupported archive format")
	}
	check, err := assemble(a.Protocol, a.Connector)
	if err != nil {
		return Archive{}, err
	}
	if a.ProtocolDigest != check.ProtocolDigest || a.ConnectorDigest != check.ConnectorDigest {
		return Archive{}, errors.New("archive section digest mismatch")
	}
	return check, nil
}
