package site

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
)

// Only omission requests direct egress. A template renderer must not turn
// an absent or unresolved credential reference into a direct connection.
func (t *Target) UnmarshalJSON(b []byte) error {
	type wire Target
	var presence struct {
		Ref jsontext.Value `json:"proxy_env"`
	}
	if err := json.Unmarshal(b, &presence); err != nil {
		return err
	}
	if err := json.Unmarshal(b, (*wire)(t), json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if presence.Ref != nil && t.ProxyEnv == "" {
		return errors.New("proxy_env cannot be null or empty")
	}
	return nil
}
