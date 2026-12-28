package meter

import (
	"encoding/json/v2"
	"testing"
)

func TestTailEvidence(t *testing.T) {
	input := Units{Input: 100000, Cached: 80000, Output: 2000}
	c := New(true, false)
	c.Observe(input, "")
	c.Observe(input, "")
	if got := c.Evidence(); got != (Evidence{Verified, Units{Input: 20000, Cached: 80000, Output: 2000}}) {
		t.Fatal(got)
	}
	c.Observe(Units{}, "")
	c.Observe(input, "")
	if c.Evidence().State != Conflict {
		t.Fatal("counter rollback lost")
	}
	for _, u := range []Units{{Input: 100, Cached: 120, Output: 1}, {Output: -1}, {Input: MaxCount + 1}, {CacheWrite: MaxCount + 1}} {
		c = New(true, false)
		c.Observe(u, "")
		if c.Evidence().State != Conflict {
			t.Fatal(u)
		}
	}
}

func TestDeltaRequiresStableIdentity(t *testing.T) {
	for _, id := range []string{"", "a"} {
		c := New(false, true)
		if c.Evidence().State != Missing {
			t.Fatal("missing != free")
		}
		c.Observe(Units{Input: 3, Cached: 2, Output: 1}, "a")
		c.Observe(Units{Input: 3, Cached: 2, Output: 1}, "a")
		c.Observe(Units{Input: 0, Cached: 0, Output: 2}, "b")
		if got := c.Evidence(); got.Units != (Units{Input: 3, Cached: 2, Output: 3}) {
			t.Fatal(got)
		}
		c.Observe(Units{Input: 1, Cached: 1, Output: 1}, id)
		if c.Evidence().State != Conflict {
			t.Fatal(id)
		}
	}
}

func FuzzBound(f *testing.F) {
	f.Add(uint32(100), uint32(80), uint32(10), uint32(1), uint32(2))
	f.Fuzz(func(t *testing.T, i, c, o, a, b uint32) {
		input, output := int64(i%MaxCount), int64(o%MaxCount)
		cached := int64(c) % (input + 1)
		write := int64(o % MaxRate)
		written := int64(a) % (input - cached + 1)
		r := Rates{Input: int64(a % MaxRate), Cached: int64(b % MaxRate), Output: MaxRate, CacheWrite: &write}
		bound, e := r.Bound(input, output)
		cost, err := r.Cost(Units{Input: input - cached - written, Cached: cached, Output: output, CacheWrite: written})
		if err != nil || e != nil || cost < 0 || cost > bound {
			t.Fatalf("cost %d, bound %d", cost, bound)
		}
	})
}

func TestSeparateCacheWriteQuote(t *testing.T) {
	var r Rates
	const legacy = `{"input":3,"cached":1,"output":5}`
	if err := json.Unmarshal([]byte(legacy), &r); err != nil {
		t.Fatal(err)
	}
	if raw, err := json.Marshal(r); err != nil || string(raw) != legacy {
		t.Fatal(string(raw), err)
	}
	u := Units{Input: 2, Cached: 3, Output: 4, CacheWrite: 5}
	if _, err := r.Cost(u); err == nil {
		t.Fatal("missing write rate")
	}
	for _, quoted := range []int64{0, 8, MaxRate} {
		r.CacheWrite = &quoted
		raw, err := json.Marshal(r)
		var got Rates
		if err != nil || json.Unmarshal(raw, &got) != nil || got.CacheWrite == nil || *got.CacheWrite != quoted {
			t.Fatal(string(raw), err)
		}
		if n, err := got.Cost(u); err != nil || n != 29+5*quoted {
			t.Fatal(n, err)
		}
		if n, err := got.Bound(10, 4); err != nil || n != 10*max(3, quoted)+20 {
			t.Fatal(n, err)
		}
	}
}

func TestCacheWriteRateBounds(t *testing.T) {
	var r Rates
	for _, bad := range []int64{-1, MaxRate + 1} {
		r.CacheWrite = &bad
		if r.Validate() == nil {
			t.Fatal(bad)
		}
	}
}

func TestOneCallHasExclusivePricing(t *testing.T) {
	for _, bad := range []string{`{"call":null}`, `{"call":-1}`, `{"call":1000001}`, `{"call":1.0}`, `{"call":7,"input":0}`,
		`{"call":"1"}`, `{"call":0,"call":0}`, `{"call":1,"cache_write":null}`} {
		var r Rates
		if json.Unmarshal([]byte(bad), &r) == nil {
			t.Fatal(bad)
		}
	}
	u := Units{Calls: 1}
	if _, err := (Rates{}).Cost(u); err == nil {
		t.Fatal("token rate applied to a call")
	}
	for _, price := range []int64{0, 7, MaxRate} {
		r := Rates{Call: &price}
		for _, bad := range []Units{{}, {Calls: 2}, {Calls: 1, Input: 1}, {Output: 1}} {
			if _, err := r.Cost(bad); err == nil {
				t.Fatal("mixed", bad)
			}
		}
		if cost, err := r.Cost(u); err != nil || cost != price {
			t.Fatal(cost, err)
		}
		if ceiling, err := r.Bound(1000, 10); err != nil || ceiling != price {
			t.Fatal(ceiling, err)
		}
	}
}
