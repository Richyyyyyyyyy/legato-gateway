package protocol

// Both sides share paths to whole observations. Check the ingress and source
// counters independently before a connector can replace either representation.
func (x Exchange) validMeterFields(o object) bool {
	u := x.Protocol.Usage
	if x.Protocol.Request.groupedTools() != nil && hasValue(o[u.Path]) && !closedCounts(o[u.Path], u.countPaths(), "") {
		return false
	}
	if _, ok := o.checkedMeasurement(u.EventID); !ok {
		return false
	}
	for _, path := range []string{u.Path, u.Alternate} {
		raw, ok := o.checkedMeasurement(path)
		if !ok {
			return false
		}
		if raw.Kind() != '{' {
			continue
		}
		observed, err := parseObject(raw)
		if err != nil || !u.exactCounts(observed) {
			return false
		}
		if x.Source != nil && !x.Source.exactCounts(observed) {
			return false
		}
	}
	return true
}

func (u UsageSpec) countPaths() []string {
	return []string{u.Input, u.Output, u.Cached, u.CachedAlias, u.Total, u.CacheWrite, u.CacheWriteAlt, u.IncludedOutput}
}

func (u UsageSpec) exactCounts(o object) bool {
	for _, path := range u.countPaths() {
		if _, ok := o.checkedMeasurement(path); !ok {
			return false
		}
	}
	return true
}
