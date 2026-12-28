package protocol

import (
	"errors"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// Discovery declares one collection and one direct child per public name.
// Only fields from the approved projection can reach either response.
type Discovery struct {
	Path   string `json:"path"`
	Items  string `json:"items"`
	ID     string `json:"id"`
	Tag    string `json:"tag"`
	List   string `json:"list"`
	Item   string `json:"item"`
	Labels string `json:"labels,omitempty"`
	Label  string `json:"label,omitempty"`
}

func (d Discovery) validate() error {
	if !ValidPath(d.Path) || !unique([]string{d.List, d.Item}, contract.ID) {
		return errors.New("invalid discovery path or tags")
	}
	fields := []string{d.ID, d.Tag, d.Items}
	if d.Label != "" || d.Labels != "" {
		if !contract.ID(d.Label) {
			return errors.New("missing or invalid discovery label")
		}
		fields = append(fields, d.Labels)
	}
	if !unique(fields, fieldPattern.MatchString) || !disjoint(fields) {
		return errors.New("invalid or overlapping discovery fields")
	}
	return nil
}

type DiscoveredModel struct {
	Name   string
	Labels []string
}

func (d Discovery) Detail(m DiscoveredModel) map[string]any {
	row := map[string]any{d.Tag: d.Item, d.ID: m.Name}
	if d.Labels != "" {
		row[d.Labels] = m.Labels
	}
	return row
}

func (d Discovery) Render(models []DiscoveredModel) map[string]any {
	items := make([]map[string]any, 0, len(models))
	for _, m := range models {
		items = append(items, d.Detail(m))
	}
	return map[string]any{d.Tag: d.List, d.Items: items}
}
