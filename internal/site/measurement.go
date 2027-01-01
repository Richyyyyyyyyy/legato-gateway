package site

import "errors"

// Measurement describes a compiled model, before policy or account filtering.
// It contains no bindings, traffic, credentials or release state.
type Measurement struct {
	Image       *ImageListing `json:"image,omitzero"`
	Site        string        `json:"site"`
	Model       string        `json:"model"`
	Protocol    string        `json:"protocol"`
	MaxInput    int64         `json:"max_input"`
	MaxOutput   int64         `json:"max_output"`
	Targets     int           `json:"targets"`
	Unit        string        `json:"unit"`
	CacheWrites string        `json:"cache_writes"`
}

// MeterFor takes an internal ID, never a public name. Compilation requires
// every connector of this protocol to agree on separately billed writes
// and on any mandatory zero observation. A missing price proves neither.
func (r *Runtime) MeterFor(id string) (Measurement, error) {
	m, ok := r.Models[id]
	if !ok {
		return Measurement{}, errors.New("unknown model ID")
	}
	route, ok := r.routeForProtocol(m.Protocol)
	if !ok || len(r.modelTargets[id]) == 0 {
		return Measurement{}, errors.New("no installed model route")
	}
	u := route.Usage
	mode := "unspecified"
	switch {
	case u.Unit != "tokens":
		mode = "not_applicable"
	case u.SeparateCacheWrite:
		mode = "separate"
	case bool(u.RequireZeroWrite):
		mode = "explicit_zero"
	}
	return Measurement{
		Site: r.Site, Model: m.ID, Protocol: m.Protocol, Targets: len(r.modelTargets[id]),
		MaxInput: m.MaxInput, MaxOutput: m.MaxOutput, Unit: u.Unit, CacheWrites: mode, Image: r.imageListing(id),
	}, nil
}
