package egress

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/netip"
	"strings"
)

// ApprovedIPs keeps Endpoint comparable. Only validated numeric addresses
// can enter the list, so commas are unambiguous and wire order is preserved.
type ApprovedIPs struct{ list string }

func (p ApprovedIPs) MarshalJSON() ([]byte, error) {
	if p.list == "" {
		return []byte("[]"), nil
	}
	return json.Marshal(strings.Split(p.list, ","))
}

func (p *ApprovedIPs) UnmarshalJSON(raw []byte) error {
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil || len(values) == 0 {
		return errDenied
	}
	seen := make(map[netip.Addr]bool, len(values))
	for _, s := range values {
		ip, err := netip.ParseAddr(s)
		if err != nil || ip.Zone() != "" || !allowed(ip, netip.Addr{}) || seen[ip.Unmap()] {
			return errDenied
		}
		seen[ip.Unmap()] = true
	}
	p.list = strings.Join(values, ",")
	return nil
}

type publicSet map[netip.Addr]bool

func (p ApprovedIPs) compile() publicSet {
	if p.list == "" {
		return nil
	}
	ips := make(publicSet)
	for s := range strings.SplitSeq(p.list, ",") {
		ips[netip.MustParseAddr(s).Unmap()] = true
	}
	return ips
}

func (ips publicSet) permits(ip, pin netip.Addr) bool {
	return allowed(ip, pin) && (ips == nil || ip.Zone() == "" && ips[ip.Unmap()])
}

// Explicit empty values must not silently disable an operator's restriction.
func (e *Endpoint) UnmarshalJSON(b []byte) error {
	type wire Endpoint
	var v wire
	if err := json.Unmarshal(b, &v, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	var presence struct {
		Proxy jsontext.Value `json:"proxy_address"`
		Local jsontext.Value `json:"local_ip"`
	}
	if err := json.Unmarshal(b, &presence); err != nil {
		return err
	}
	if presence.Local != nil && v.ApprovedIPs != (ApprovedIPs{}) {
		return errDenied
	}
	if presence.Proxy != nil {
		addr, err := netip.ParseAddrPort(v.ProxyAddress)
		if err != nil || addr.Port() == 0 || addr.Addr().Zone() != "" {
			return errProxy
		}
	}
	*e = Endpoint(v)
	return nil
}
