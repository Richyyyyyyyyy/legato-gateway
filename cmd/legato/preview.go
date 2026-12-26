package main

import (
	"errors"
	"flag"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/bundle"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/contract"
	"github.com/Richyyyyyyyyy/legato-gateway/internal/policy"
)

// preview accepts only synthetic decision facts. It does not open the site,
// resolve a secret, connect to PostgreSQL or create an outbound transport.
func preview(args []string) error {
	fs := flag.NewFlagSet("preview", flag.ContinueOnError)
	path := fs.String("file", "", "scenario document")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *path == "" || fs.NArg() != 0 {
		return errors.New("expected -file SCENARIO")
	}
	b, err := contract.File(*path, bundle.MaxSize)
	if err != nil {
		return err
	}
	var s struct {
		Format string          `json:"format"`
		Policy policy.Document `json:"policy"`
		Facts  policy.Facts    `json:"facts"`
	}
	if err = contract.Decode(b, &s); err != nil {
		return err
	}
	if s.Format != bundle.Format {
		return errors.New("unknown scenario format")
	}
	if err = s.Facts.Validate(); err != nil {
		return err
	}
	p, err := policy.Compile(s.Policy)
	if err != nil {
		return err
	}
	decision, err := p.Decide(s.Facts)
	if err != nil {
		return err
	}
	return output(map[string]any{"prediction": decision})
}
