package protocol

// An ordered lifecycle forbids invoices before completion. Its closed
// output grammar also applies to buffered text and function replies.
func (p Protocol) zeroWriteProfile() bool {
	u := p.Usage
	if p.Stream == nil || p.Stream.Order == nil || p.Stream.Functions == nil || p.Response.Functions == nil || p.Response.ReferencePrefix != "" {
		return false
	}
	if u.CacheWrite == "" || u.CacheWriteAlt != "" || u.SeparateCacheWrite || !u.CacheIncluded || u.Cached == "" || u.CachedAlias != "" || u.Total == "" || u.TotalOptional {
		return false
	}
	return u.exactWritePath()
}

func (u UsageSpec) exactWritePath() bool {
	for _, field := range u.countPaths() {
		if !consistentNames(field, u.CacheWrite) {
			return false
		}
	}
	return true
}

func (c Connector) approvesZeroWrite(u UsageSpec) bool {
	if c.Usage != nil && c.Usage.RequireZeroWrite {
		return false
	}
	if !u.RequireZeroWrite {
		return c.ZeroWrite == ""
	}
	return c.ZeroWrite != "" && c.ZeroWrite == u.CacheWrite && c.Streaming && c.Usage == nil && c.Envelope == "" && c.MeterTest != nil
}
