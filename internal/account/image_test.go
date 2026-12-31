package account

import (
	"errors"
	"testing"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func TestImageQuoteIsExclusive(t *testing.T) {
	q := Quote{Authority: ImageVersion, Unit: "image", Width: 2048, Height: 1, Currency: "USD", Scale: Scale, Epoch: 1, Revision: 1, Ceiling: 53}
	u := meter.Units{Image: meter.Image{Count: 1, Width: q.Width, Height: q.Height}}
	if !q.MatchesImage(2048, 1) || q.MatchesImage(1, 2048) {
		t.Fatal("size not pinned")
	}
	for _, edit := range []func(*Quote){
		func(p *Quote) { p.Unit = "" },
		func(p *Quote) { p.Width = 0 },
		func(p *Quote) { p.Height = 2049 },
		func(p *Quote) { p.Unit = "call"; p.Authority = CallVersion },
		func(p *Quote) { p.Unit = ""; p.Authority = Version },
	} {
		p := q
		edit(&p)
		if p.valid() {
			t.Fatal("crossed units", p)
		}
	}
	for _, bad := range []meter.Units{{}, {Calls: 1}, {Input: 1}, {Image: u.Image, Input: 1}, {Image: meter.Image{Count: 1, Width: 1, Height: 2048}}} {
		if _, err := Settle(t.Context(), nil, "abc", q, true, bad); !errors.Is(err, ErrContract) {
			t.Fatal("unapproved capture", bad)
		}
	}
	for _, amount := range []int64{0, 52, 53, 54} {
		out := Result{Captured: true, Amount: amount}
		if out.valid(q, true) != (amount == 53) || out.valid(q, false) {
			t.Fatal("wrong price")
		}
	}
}

func TestNoMixedImageReservation(t *testing.T) {
	r := Reservation{Site: "one", Grant: Grant{Principal: "a", Template: "b", Models: []string{"m"}, Stamp: "v1"},
		Model: "m", Request: "r", Expires: time.Now().Add(time.Hour), Width: 1, Height: 2048}
	if !r.valid() {
		t.Fatal("refused a valid size")
	}
	for _, edit := range []func(*Reservation){
		func(p *Reservation) { p.Width = 0 },
		func(p *Reservation) { p.Height = 2049 },
		func(p *Reservation) { p.Call = true },
		func(p *Reservation) { p.CacheWrite = true },
		func(p *Reservation) { p.Input = 1 },
		func(p *Reservation) { p.Output = 1 },
	} {
		x := r
		edit(&x)
		if _, err := Reserve(t.Context(), nil, x); !errors.Is(err, ErrContract) {
			t.Fatal("wrong reservation", x)
		}
	}
}
