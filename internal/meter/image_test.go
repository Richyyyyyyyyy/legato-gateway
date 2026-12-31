package meter

import (
	"encoding/json/v2"
	"testing"
)

func TestImageRateIsNotACall(t *testing.T) {
	var tariff Rates
	if err := json.Unmarshal([]byte(`{"image":12}`), &tariff); err != nil {
		t.Fatal(err)
	}
	var receipt Units
	const raw = `{"image":{"count":1,"width":1536,"height":1024}}`
	if err := json.Unmarshal([]byte(raw), &receipt); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(receipt)
	if err != nil || string(data) != raw {
		t.Fatal("image receipt shape", err, string(data))
	}
	if tariff.Image == nil || *tariff.Image != 12 || tariff.Unit() != "image" {
		t.Fatal("not an image tariff")
	}
}

func TestSingleImageCeiling(t *testing.T) {
	receipt := Units{Image: Image{Count: 1, Width: 1536, Height: 1024}}
	for _, price := range []int64{0, 12, MaxRate} {
		rate := Rates{Image: &price}
		cost, err := rate.Cost(receipt)
		if err != nil || cost != price {
			t.Fatal("price", cost, err)
		}
		if top, err := rate.Bound(100, 1); err != nil || top != cost {
			t.Fatal("ceiling", top, err)
		}
		if _, err := rate.Bound(100, 2); err == nil {
			t.Fatal("multiple images")
		}
		b, err := json.Marshal(rate)
		var roundTrip Rates
		if err != nil || json.Unmarshal(b, &roundTrip) != nil || roundTrip.Image == nil || *roundTrip.Image != price {
			t.Fatal("wire price", err)
		}
		for _, other := range []Rates{{Input: 1}, {Call: &price}} {
			if _, err := other.Cost(receipt); err == nil {
				t.Fatal("image treated as another unit")
			}
		}
	}
}

func TestInvalidImageRatesAndReceipts(t *testing.T) {
	for _, raw := range []string{`{"image":null}`, `{"image":-1}`, `{"image":1000001}`, `{"image":"2"}`,
		`{"call":1,"image":0}`, `{"image":2,"output":0}`, `{"image":1,"image":1}`, `{"image":2,"cached":0,"input":0,"output":0}`} {
		var price Rates
		if err := json.Unmarshal([]byte(raw), &price); err == nil {
			t.Fatal("invalid image price", raw)
		}
	}
	rate := Rates{Image: new(int64)}
	for _, q := range []Rates{{Image: new(int64), Call: new(int64)}, {Image: new(int64), CacheWrite: new(int64)}, {Image: new(int64), Output: 1}} {
		if q.Validate() == nil {
			t.Fatal("accepted mixed dimension")
		}
		if _, err := json.Marshal(q); err == nil {
			t.Fatal("marshaled mixed price")
		}
	}
	ok := Image{Count: 1, Width: 2048, Height: 1152}
	for _, r := range []Units{{Image: Image{Count: 1}}, {Image: Image{Count: 2, Width: 1, Height: 1}}, {Image: Image{Count: 1, Width: -1, Height: 2}},
		{Image: Image{Count: 1, Width: 1, Height: MaxCount + 1}}, {Image: ok, Input: 1}, {Image: ok, CacheWrite: 1}, {Image: ok, Calls: 1}} {
		if _, err := rate.Cost(r); err == nil {
			t.Fatal("mixed or invalid count", r)
		}
		if _, err := json.Marshal(r); err == nil {
			t.Fatal("marshaled invalid evidence", r)
		}
	}
	for _, r := range []Units{{}, {Input: 1}, {Calls: 1}} {
		if _, err := rate.Cost(r); err == nil {
			t.Fatal("missing image", r)
		}
	}
}

func TestImageEvidenceRejectsChangedGeometry(t *testing.T) {
	image := Units{Image: Image{Count: 1, Width: 2048, Height: 1152}}
	c := New(false, false)
	c.Observe(image, "")
	c.Observe(image, "")
	if got := c.Evidence(); got.State != Verified || got.Units != image {
		t.Fatal(got)
	}
	raw, err := json.Marshal(image, json.StringifyNumbers(true))
	if err != nil || string(raw) != `{"image":{"count":"1","width":"2048","height":"1152"}}` {
		t.Fatal(string(raw), err)
	}
	changed := image
	changed.Image.Height++
	for _, other := range []Units{changed, {}, {Calls: 1}} {
		for _, pair := range [][2]Units{{image, other}, {other, image}} {
			c = New(false, false)
			c.Observe(pair[0], "")
			c.Observe(pair[1], "")
			if got := c.Evidence(); got.State != Conflict {
				t.Fatal("receipt changed", got)
			}
		}
	}
	for _, c := range []*Counter{New(true, false), New(false, true)} {
		c.Observe(image, "a")
		if c.Evidence().State != Conflict {
			t.Fatal("overlapping or incremental image count")
		}
	}
}

func TestDisjointMeterWireCompatibility(t *testing.T) {
	for _, raw := range []string{`{"input":7,"cached":1,"output":3}`, `{"input":7,"cached":1,"output":3,"cache_write":4}`, `{"calls":1}`} {
		var u Units
		if err := json.Unmarshal([]byte(raw), &u); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(u)
		if err != nil || string(encoded) != raw {
			t.Fatalf("changed prior wire format %s", encoded)
		}
		if u.TokensOnly() != (u.Calls == 0) {
			t.Fatal("wrong unit")
		}
	}
	for _, raw := range []string{`{"input":7,"cached":1,"output":3}`, `{"call":0}`, `{"image":0}`} {
		var r Rates
		if err := json.Unmarshal([]byte(raw), &r); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(r)
		if err != nil || string(encoded) != raw {
			t.Fatalf("changed previous rate %s", encoded)
		}
	}
}
