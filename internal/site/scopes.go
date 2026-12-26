package site

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
)

// Membership comes from the reviewed site, never from a management request.
type Group struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func validName(name string) bool {
	return strings.TrimSpace(name) != "" && utf8.RuneCountInString(name) <= 80 && strings.IndexFunc(name, unicode.IsControl) < 0
}

func (r *Runtime) configureGroups(groups []Group) error {
	if len(groups) > 4096 {
		return errors.New("too many groups")
	}
	for _, g := range groups {
		if !contract.ID(g.ID) || !validName(g.Name) || r.Groups[g.ID].ID != "" {
			return errors.New("invalid or duplicate group")
		}
		r.Groups[g.ID] = g
	}
	return nil
}

type overrides struct {
	Site   string            `json:"site,omitempty"`
	Groups map[string]string `json:"groups,omitempty"`
	Keys   map[string]string `json:"keys,omitempty"`
}

func (o overrides) clone() overrides {
	next := overrides{Site: o.Site, Groups: map[string]string{}, Keys: map[string]string{}}
	maps.Copy(next.Groups, o.Groups)
	maps.Copy(next.Keys, o.Keys)
	return next
}

func (o overrides) resolve(k Key) (string, string) {
	if p := o.Keys[k.ID]; p != "" {
		return p, "key"
	}
	if p := o.Groups[k.Group]; p != "" {
		return p, "group"
	}
	if o.Site != "" {
		return o.Site, "site"
	}
	return k.Policy, "initial"
}

type GroupBinding struct {
	Group
	Policy    string `json:"policy"`
	Effective string `json:"effective"`
}

type KeyBinding struct {
	ID        string `json:"id"`
	Group     string `json:"group"`
	Mode      string `json:"mode"`
	Policy    string `json:"policy"`
	Effective string `json:"effective"`
	Source    string `json:"source"`
}

type ScopeView struct {
	Site       string         `json:"site"`
	Revision   int64          `json:"revision"`
	Generation int64          `json:"generation"`
	Default    string         `json:"default_policy"`
	Groups     []GroupBinding `json:"groups"`
	Keys       []KeyBinding   `json:"keys"`
}

func (r *Runtime) Scopes(h Release) ScopeView {
	view := ScopeView{Site: h.Site, Revision: h.Revision, Generation: h.Generation, Default: h.scopes.Site}
	for _, id := range slices.Sorted(maps.Keys(r.Groups)) {
		p := h.scopes.Groups[id]
		effective := p
		if effective == "" {
			effective = h.scopes.Site
		}
		view.Groups = append(view.Groups, GroupBinding{r.Groups[id], p, effective})
	}
	for _, id := range slices.Sorted(maps.Keys(r.Keys)) {
		k := r.Keys[id]
		p, source := h.scopes.resolve(k)
		view.Keys = append(view.Keys, KeyBinding{id, k.Group, k.Mode, h.scopes.Keys[id], p, source})
	}
	return view
}

type Scope struct {
	Kind  string   `json:"kind"`
	Group string   `json:"group,omitempty"`
	Keys  []string `json:"keys,omitempty"`
}

func (s Scope) Valid() bool {
	switch s.Kind {
	case "site":
		return s.Group == "" && s.Keys == nil
	case "group":
		return contract.ID(s.Group) && s.Keys == nil
	case "keys":
		if s.Group != "" || len(s.Keys) < 1 || len(s.Keys) > 256 {
			return false
		}
		for i, id := range s.Keys {
			if !contract.ID(id) || slices.Contains(s.Keys[:i], id) {
				return false
			}
		}
		return true
	}
	return false
}

func (r *Runtime) members(s Scope) ([]string, error) {
	if !s.Valid() {
		return nil, ErrDenied
	}
	if s.Kind == "keys" {
		ids := slices.Clone(s.Keys)
		for _, id := range ids {
			if _, ok := r.Keys[id]; !ok {
				return nil, ErrDenied
			}
		}
		slices.Sort(ids)
		return ids, nil
	}
	if s.Kind == "group" && r.Groups[s.Group].ID == "" {
		return nil, ErrDenied
	}
	var ids []string
	for id, k := range r.Keys {
		if s.Kind == "site" || s.Group == k.Group {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, nil
}

type ScopeEdit struct {
	Scope    Scope
	Policy   string
	Rollback int64
}

type ImpactItem struct {
	Key          string `json:"key"`
	Group        string `json:"group"`
	Before       string `json:"before"`
	After        string `json:"after"`
	SourceBefore string `json:"source_before"`
	SourceAfter  string `json:"source_after"`
	Status       string `json:"status"`
	Reason       string `json:"reason,omitempty"`
}

type Impact struct {
	Revision   int64        `json:"revision"`
	Generation int64        `json:"generation"`
	Scope      Scope        `json:"scope"`
	Policy     string       `json:"policy"`
	Allowed    bool         `json:"allowed"`
	Items      []ImpactItem `json:"items"`
	next       overrides
	changed    int
}

func assign(m map[string]string, id, preset string) {
	if preset == "" {
		delete(m, id)
	} else {
		m[id] = preset
	}
}

// Restoring a selection copies only the explicit values from its old layer.
// Other groups, exceptions and the current parents remain untouched.
func (e ScopeEdit) apply(o, old overrides) (overrides, string) {
	next := o.clone()
	p := e.Policy
	switch e.Scope.Kind {
	case "site":
		if e.Rollback != 0 {
			p = old.Site
		}
		next.Site = p
	case "group":
		if e.Rollback != 0 {
			p = old.Groups[e.Scope.Group]
		}
		assign(next.Groups, e.Scope.Group, p)
	case "keys":
		for index, id := range e.Scope.Keys {
			value := e.Policy
			if e.Rollback != 0 {
				value = old.Keys[id]
			}
			assign(next.Keys, id, value)
			if index == 0 {
				p = value
			} else if p != value {
				p = ""
			}
		}
	}
	return next, p
}

func (i *Impact) include(c Catalog, h Release, k Key) error {
	item := ImpactItem{Key: k.ID, Group: k.Group, Status: "unchanged"}
	item.Before, item.SourceBefore = h.scopes.resolve(k)
	if h.Bindings[k.ID] != item.Before {
		return ErrStale
	}
	item.After, item.SourceAfter = i.next.resolve(k)
	switch {
	case c.CheckPolicy(k, item.After) != nil:
		item.Status, item.Reason, i.Allowed = "blocked", "policy_incompatible", false
	case item.Before != item.After || item.SourceBefore != item.SourceAfter:
		item.Status = "change"
		i.changed++
	case i.Scope.Kind != "keys" && item.SourceAfter == "key", i.Scope.Kind == "site" && item.SourceAfter == "group":
		item.Status = "preserved"
	}
	i.Items = append(i.Items, item)
	return nil
}
