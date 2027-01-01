package protocol

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	attemptHeader = regexp.MustCompile(`(?i)^x-[a-z][a-z0-9-]{0,40}-attempt-id$`)
	versionHeader = regexp.MustCompile(`(?i)^[a-z][a-z0-9-]{0,45}-(?:version|revision)$`)
	sessionHeader = regexp.MustCompile(`(?i)^[a-z][a-z0-9-]{0,45}-session(?:-id)?$`)
	versionValue  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

func credentialHeader(name string) bool {
	n := strings.ToLower(name)
	return n == "authorization" || n == "api-key" || strings.HasPrefix(n, "x-api-") || strings.HasSuffix(n, "-api-key")
}

func reserved(name string) bool {
	n := strings.ToLower(name)
	for _, prefix := range []string{"proxy-", "sec-", "legato-", "x-legato-", "x-forwarded-", "access-control-", "content-", "transfer-", "if-"} {
		if strings.HasPrefix(n, prefix) {
			return true
		}
	}
	return !fieldPattern.MatchString(name) || strings.Contains(n, "_") || n == "mime-version"
}

// Fixed version labels and opaque session handles have distinct sinks. No
// request value can be copied into a header by an archive.
func (c Connector) checkHeaders() error {
	used := map[string]bool{}
	if c.Auth != nil {
		if !c.Auth.valid() {
			return errors.New("connector auth.name must be Authorization or an approved API key header")
		}
		used[strings.ToLower(c.Auth.Name)] = true
	}
	if n := c.SessionHeader; n != "" {
		if reserved(n) || !sessionHeader.MatchString(n) || used[strings.ToLower(n)] {
			return errors.New("invalid or overlapping session_header")
		}
		used[strings.ToLower(n)] = true
	}
	if n := c.AttemptHeader; n != "" {
		if reserved(n) || !attemptHeader.MatchString(n) || used[strings.ToLower(n)] {
			return errors.New("invalid or overlapping attempt_header")
		}
		used[strings.ToLower(n)] = true
	}
	return c.checkLabels(used)
}
func (c Connector) checkLabels(used map[string]bool) error {
	if len(c.Headers) > 4 {
		return errors.New("at most four fixed version headers")
	}
	for n, v := range c.Headers {
		if !versionHeader.MatchString(n) || reserved(n) || !versionValue.MatchString(v) || used[strings.ToLower(n)] {
			return fmt.Errorf("headers.%s: expected a distinct fixed version or revision label", n)
		}
		used[strings.ToLower(n)] = true
	}
	return nil
}

func (c Connector) checkMapping(s RequestSpec) error {
	// Only rename existing top-level fields. Neither new business input nor
	// alternate sources for a protected value may be introduced by a connector.
	allowed := map[string]bool{s.Model: true, s.Limit: true, s.Content: true, s.Stream: true, s.Tools: true}
	if s.StreamFlag != nil {
		allowed[s.StreamFlag.Field] = true
	}
	for _, k := range s.optionNames() {
		allowed[k] = true
	}
	seen := map[string]bool{}
	for field := range allowed {
		seen[strings.ToLower(field)] = true
	}
	for from, to := range c.Rename {
		folded := strings.ToLower(to)
		if strings.EqualFold(to, s.LimitAlias) && (from != s.Limit || to != s.LimitAlias) {
			return errors.New("only the limit may map to its exact input alias")
		}
		if from == "" || !allowed[from] || !fieldPattern.MatchString(to) || seen[folded] {
			return fmt.Errorf("rename.%s: require a declared source and a distinct new field", from)
		}
		seen[folded] = true
	}
	return nil
}

func (c Connector) wireName(name string) string {
	if renamed, ok := c.Rename[name]; ok {
		return renamed
	}
	return name
}

func (c Connector) wireSpec(s RequestSpec, o object) RequestSpec {
	// Only the selected outbound spelling may pass the second parse.
	s.LimitAlias = ""
	if len(c.Rename) == 0 {
		return s
	}
	for from, to := range c.Rename {
		if v, ok := o[from]; ok {
			o[to] = v
			delete(o, from)
		}
	}
	field := c.wireName
	s.Model, s.Content, s.Limit = field(s.Model), field(s.Content), field(s.Limit)
	s.Stream, s.Tools = field(s.Stream), field(s.Tools)
	if f := s.StreamFlag; f != nil {
		s.StreamFlag = &Flag{Field: field(f.Field), Key: f.Key}
	}
	if m := s.FunctionMode; m != nil {
		s.FunctionMode = &ItemTag{Field: field(m.Field), Value: m.Value}
	}
	s.Options = remapOptions(s.Options, field)
	s.EnumObjects = remapOptions(s.EnumObjects, field)
	s.FixedFlags = remapOptions(s.FixedFlags, field)
	return s
}
