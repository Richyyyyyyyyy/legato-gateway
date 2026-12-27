package journal

import (
	"testing"
	"time"
)

func TestWriteDeadlineUsesEarliestApproval(t *testing.T) {
	now := time.Now()
	early, late := now.Add(time.Second), now.Add(time.Minute)
	for _, test := range []struct {
		name     string
		approval *time.Time
		grant    time.Time
		want     *time.Time
	}{
		{"no limits", nil, time.Time{}, nil},
		{"only site", &early, time.Time{}, &early},
		{"only ingress", nil, late, &late},
		{"site expires first", &early, late, &early},
		{"ingress expires first", &late, early, &early},
	} {
		t.Run(test.name, func(t *testing.T) {
			ticket := Ticket{grantUntil: test.grant}
			got := ticket.WriteDeadline(test.approval)
			if (got == nil) != (test.want == nil) || got != nil && !got.Equal(*test.want) {
				t.Fatalf("write deadline %v, want %v", got, test.want)
			}
		})
	}
}
