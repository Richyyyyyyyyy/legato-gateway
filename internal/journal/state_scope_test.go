package journal

import (
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/site"
)

func TestRetainedStateEndsAtEarlierLimit(t *testing.T) {
	now := time.Now()
	r := referenceOrigin{sent: now, finished: now.Add(70 * time.Second)}
	if !r.expires(600, nil).Equal(r.finished.Add(10 * time.Minute)) {
		t.Fatal("changed local contract")
	}
	for _, tc := range []struct {
		seconds int32
		want    int
	}{
		{30, 30}, {90, 90}, {670, 670}, {3600, 670},
	} {
		if got := r.expires(600, &site.StateScope{RetentionSeconds: tc.seconds}); !got.Equal(now.Add(time.Duration(tc.want) * time.Second)) {
			t.Fatal(tc, got)
		}
	}
	r.sent = r.finished.Add(time.Second)
	if !r.expires(600, &site.StateScope{RetentionSeconds: 90}).IsZero() {
		t.Fatal("inverted times")
	}
}
