package protocol

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"testing"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

func samplePNG(t testing.TB, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestMeasuredStillImage(t *testing.T) {
	for _, d := range [][2]int{{1, 1}, {1536, 1024}, {2048, 1152}, {1152, 2048}} {
		raw := samplePNG(t, d[0], d[1])
		got, err := measuredPNG(base64.StdEncoding.EncodeToString(raw))
		if err != nil || got != (meter.Image{Count: 1, Width: int64(d[0]), Height: int64(d[1])}) {
			t.Fatal("missing output dimensions", got, err)
		}
	}
}

func insertPNGChunk(raw []byte, kind string) []byte {
	// Insert a validly framed ancillary chunk just after the 13-byte header.
	extra := make([]byte, 20)
	binary.BigEndian.PutUint32(extra[:4], 8)
	copy(extra[4:8], kind)
	binary.BigEndian.PutUint32(extra[8:12], 2)
	binary.BigEndian.PutUint32(extra[16:20], crc32.ChecksumIEEE(extra[4:16]))
	return bytes.Join([][]byte{raw[:33], extra, raw[33:]}, nil)
}

func TestUnverifiablePNG(t *testing.T) {
	good := samplePNG(t, 12, 10)
	broken := bytes.Clone(good)
	broken[len(broken)-14] ^= 1
	short := bytes.Clone(good)
	binary.BigEndian.PutUint32(short[33:37], 0xffffffff)
	tests := map[string][]byte{
		"header only": good[:33], "no pixels": good[:8], "broken checksum": broken,
		"one byte missing": good[:len(good)-1], "trailing": append(bytes.Clone(good), 1),
		"joined": append(bytes.Clone(good), good...), "oversized": samplePNG(t, maxImageEdge+1, 1),
		"bad length": short,
	}
	for _, kind := range []string{"acTL", "fcTL", "fdAT"} {
		tests[kind] = insertPNGChunk(good, kind)
	}
	for name, raw := range tests {
		if img, err := measuredPNG(base64.StdEncoding.EncodeToString(raw)); err == nil || img != (meter.Image{}) {
			t.Fatal(name, img)
		}
	}
	valid := base64.StdEncoding.EncodeToString(good)
	for _, wrong := range []string{"", valid + "\r\n", valid[:5] + "!" + valid[6:], "data:image/png;base64," + valid} {
		if _, err := measuredPNG(wrong); err == nil {
			t.Fatal("noncanonical base64")
		}
	}
}
