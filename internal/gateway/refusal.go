package gateway

import (
	"net/http"
	"strconv"
)

// Preserve the approved ingress error class without forwarding upstream
// content or treating the status as evidence that the model did not run.
func (c *call) upstreamFailure(res *http.Response, code string) {
	status := http.StatusBadGateway
	if c.delegated {
		switch res.StatusCode {
		case 400, 413, 422, 429, 503, 504:
			status = res.StatusCode
		}
		if status == 429 || status == 503 {
			if values := res.Header.Values("Retry-After"); len(values) == 1 {
				if seconds, err := strconv.ParseUint(values[0], 10, 16); err == nil && seconds <= 3600 {
					c.w.Header().Set("Retry-After", strconv.FormatUint(seconds, 10))
				}
			}
		}
	}
	failure(c.w, status, code)
}
