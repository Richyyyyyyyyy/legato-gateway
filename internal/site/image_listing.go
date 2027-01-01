package site

import (
	"encoding/json/v2"
	"errors"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/account"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// ImageListing belongs to the operator-approved site. It is distinct from
// public GET discovery, any customer price and any credential binding.
type ImageListing struct {
	PublicName     string `json:"public_name"`
	Label          string `json:"label"`
	Width          int64  `json:"width"`
	Height         int64  `json:"height"`
	SourceRequired bool   `json:"source_required"`
	Scope          string `json:"scope_sha256"`
}

func (r *Runtime) imageListing(id string) *ImageListing {
	entry, ok := r.imageListings[id]
	if !ok {
		return nil
	}
	// Meter reports must not expose mutable storage used by publication.
	return &entry
}

// The offline inspector and the database consume the same declaration.
// Hash the defaulted configuration, before resolving any secret value.
func (r *Runtime) configureImageListings(c Config) error {
	for _, m := range r.Models {
		if m.ImageLabel == "" {
			continue
		}
		route, ok := r.routeForProtocol(m.Protocol)
		if c.AccountContract != account.ImageVersion || c.ValidUntil.IsZero() || m.PublicName == "" ||
			!contract.ID(string(m.ImageLabel)) || !ok || route.Request.Image == nil {
			return errors.New("image_label requires a managed image model, public_name and valid_until")
		}
		if r.imageListings == nil {
			r.imageListings = make(map[string]ImageListing)
		}
		v := route.Request.Image
		r.imageListings[m.ID] = ImageListing{PublicName: m.Name(), Label: string(m.ImageLabel), Width: v.Width, Height: v.Height, SourceRequired: v.Source != ""}
	}
	if len(r.imageListings) == 0 {
		return nil
	}
	if err := r.uniqueImageLabels(); err != nil {
		return err
	}
	raw, err := json.Marshal(c, json.Deterministic(true))
	if err != nil {
		return err
	}
	scope := contract.Digest(raw)
	for id, entry := range r.imageListings {
		entry.Scope = scope
		r.imageListings[id] = entry
	}
	return nil
}

func (r *Runtime) uniqueImageLabels() error {
	type pair struct{ name, label string }
	seen := make(map[pair]bool, len(r.imageListings))
	for _, img := range r.imageListings {
		key := pair{img.PublicName, strings.ToLower(img.Label)}
		if seen[key] {
			return errors.New("ambiguous public image name and label")
		}
		seen[key] = true
	}
	labels := r.discoveryLabels()
	for _, m := range r.Models {
		if seen[pair{m.Name(), strings.ToLower(labels[m.Protocol])}] {
			return errors.New("image label overlaps a public catalog entry")
		}
	}
	return nil
}
