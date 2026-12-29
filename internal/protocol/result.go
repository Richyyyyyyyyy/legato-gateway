package protocol

import "github.com/Richyyyyyyyyy/legato-gateway/internal/meter"

// Result holds only withheld bytes. Complete may still reject the observed
// counts against the limits that were frozen at admission.
type Result struct {
	requireVerified bool
	reference       [32]byte
	Evidence        meter.Evidence
	final           []byte
	paths           usagePaths
	observed        []location
}

type location struct{ start, end int }
type usagePaths [2]string

// Retain only the boundaries of JSON documents that contained observations.
// A verified response needs no second pass over its content.
func (r *Result) track(u UsageSpec, start, size int) {
	r.paths = usagePaths{u.Path, u.Alternate}
	r.observed = append(r.observed, location{start, start + size})
}

// Final exposes the invoice only when the committed evidence verifies it.
// In particular, a conflict in the last frame invalidates the whole tail.
func (r Result) Final(committed meter.Evidence) []byte {
	if committed.State == meter.Verified && committed == r.Evidence {
		return r.final
	}
	// A projected answer has no public invoice to redact. Withhold the
	// whole answer if its committed evidence no longer matches.
	if r.requireVerified {
		return nil
	}
	var fields []location
	for _, doc := range r.observed {
		fields = r.paths.locations(fields, r.final[doc.start:doc.end], doc.start)
	}
	return withoutUsage(r.final, fields)
}

// A document can contain two disjoint values in either wire order.
func (paths usagePaths) locations(dst []location, body []byte, base int) []location {
	first := len(dst)
	for _, path := range paths {
		if path == "" {
			continue
		}
		value, at := locate(body, path)
		if value != nil && value.Kind() != 'n' {
			dst = append(dst, location{base + at, base + at + len(value)})
		}
	}
	if len(dst) == first+2 && dst[first].start > dst[first+1].start {
		dst[first], dst[first+1] = dst[first+1], dst[first]
	}
	return dst
}

func withoutUsage(body []byte, usage []location) []byte {
	if len(usage) == 0 {
		return body
	}
	out := make([]byte, 0, len(body))
	pos := 0
	for _, field := range usage {
		out = append(out, body[pos:field.start]...)
		out = append(out, "null"...)
		pos = field.end
	}
	return append(out, body[pos:]...)
}
