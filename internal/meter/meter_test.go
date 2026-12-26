package meter

import "testing"

func TestTailEvidence(t *testing.T) {
	input := Units{100000, 80000, 2000}
	c := New(true, false)
	c.Observe(input, "")
	c.Observe(input, "")
	if got := c.Evidence(); got != (Evidence{Verified, Units{20000, 80000, 2000}}) {
		t.Fatal(got)
	}
	c.Observe(Units{}, "")
	c.Observe(input, "")
	if c.Evidence().State != Conflict {
		t.Fatal("counter rollback lost")
	}
	for _, u := range []Units{{100, 120, 1}, {0, 0, -1}, {MaxCount + 1, 0, 0}} {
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
		c.Observe(Units{3, 2, 1}, "a")
		c.Observe(Units{3, 2, 1}, "a")
		c.Observe(Units{0, 0, 2}, "b")
		if got := c.Evidence(); got.Units != (Units{3, 2, 3}) {
			t.Fatal(got)
		}
		c.Observe(Units{1, 1, 1}, id)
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
		r := Rates{int64(a % MaxRate), int64(b % MaxRate), MaxRate}
		bound, e := r.Bound(input, output)
		cost, err := r.Cost(Units{input - cached, cached, output})
		if err != nil || e != nil || cost < 0 || cost > bound {
			t.Fatalf("cost %d, bound %d", cost, bound)
		}
	})
}
