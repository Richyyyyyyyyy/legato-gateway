package site

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
)

// Only a full approval changes resource ownership. A policy edit leaves
// the current generation and its suspension evidence in effect.
func (r *Runtime) publishCatalog(ctx context.Context, tx pgx.Tx, generation int64) error {
	if !r.Managed {
		return nil
	}
	if _, err := tx.Exec(ctx, "DELETE FROM catalog_head"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO catalog_head(generation,site,fingerprint,valid_until)
 VALUES($1,$2,$3,$4)`, generation, r.Site, r.Fingerprint, r.ApprovalExpiry()); err != nil {
		return err
	}
	labels := r.discoveryLabels()
	// Include every target for connector-wide suspension, even if the
	// deployment never appears in a template or has no public label.
	rows := make([][]any, 0, len(r.Targets))
	for _, t := range r.Targets {
		m := r.Models[t.Model]
		unit := m.Retail.Unit()
		rows = append(rows, []any{generation, t.ID, t.Connector, m.ID, m.Name(), m.Protocol, labels[m.Protocol], unit, m.Retail.CacheWrite != nil})
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"catalog_targets"},
		[]string{"generation", "target", "connector", "model", "public_name", "protocol", "label", "unit", "cache_write"}, pgx.CopyFromRows(rows)); err != nil {
		return err
	}
	if err := r.publishImageListings(ctx, tx, generation); err != nil {
		return err
	}
	return r.publishTemplates(ctx, tx, generation, labels)
}

// At most one array of approved targets per template, regardless of how
// many models share a connector. Do not expand a Key-by-model product.
// A listed image belongs only to the image view, never to discovery.
func (r *Runtime) publishTemplates(ctx context.Context, tx pgx.Tx, generation int64, labels map[string]string) error {
	rows := make([][]any, 0, len(r.Keys))
	for _, k := range r.Keys {
		if eligible := r.catalogTargets(k, labels); len(eligible) > 0 {
			rows = append(rows, []any{generation, k.ID, eligible})
		}
	}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"catalog_templates"}, []string{"generation", "template", "targets"}, pgx.CopyFromRows(rows))
	return err
}

// A legacy template may repeat model IDs. Walk the bounded target set
// once, without changing the approved configuration or its fingerprint.
func (r *Runtime) catalogTargets(k Key, labels map[string]string) []string {
	allowed := make(map[string]bool)
	for _, id := range k.Models {
		allowed[id] = true
	}
	scope := k.targetScope()
	var eligible []string
	for id, t := range r.Targets {
		_, image := r.imageListings[t.Model]
		if allowed[t.Model] && (image || labels[r.Models[t.Model].Protocol] != "") && scope.exclusion(t.Target) == "" {
			eligible = append(eligible, id)
		}
	}
	slices.Sort(eligible)
	return eligible
}

func (r *Runtime) discoveryLabels() map[string]string {
	labels := make(map[string]string)
	for _, d := range r.discovery {
		for protocol, label := range d.labels {
			labels[protocol] = label
		}
	}
	return labels
}

func (r *Runtime) publishImageListings(ctx context.Context, tx pgx.Tx, generation int64) error {
	if len(r.imageListings) == 0 {
		return nil
	}
	rows := make([][]any, 0, len(r.imageListings))
	for model, v := range r.imageListings {
		rows = append(rows, []any{generation, model, v.Label, v.Width, v.Height, v.SourceRequired, v.Scope})
	}
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"catalog_images"},
		[]string{"generation", "model", "label", "width", "height", "source_required", "scope_sha256"}, pgx.CopyFromRows(rows))
	return err
}
