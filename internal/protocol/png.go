package protocol

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image/png"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

// Read the actual dimensions before allocating the decoded raster.
// The profile accepts one still, never a frame from an animation.
const maxImageEdge = 2048

func measuredPNG(encoded string) (meter.Image, error) {
	if len(encoded) == 0 || len(encoded) > MaxResponse || strings.ContainsAny(encoded, "\r\n") {
		return meter.Image{}, ErrInvalid
	}
	data, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || !onePNG(data) {
		return meter.Image{}, ErrInvalid
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || min(config.Width, config.Height) < 1 || max(config.Width, config.Height) > maxImageEdge {
		return meter.Image{}, ErrInvalid
	}
	r := bytes.NewReader(data)
	img, err := png.Decode(r)
	if err != nil || r.Len() != 0 {
		return meter.Image{}, ErrInvalid
	}
	bounds := img.Bounds()
	return meter.Image{Count: 1, Width: int64(bounds.Dx()), Height: int64(bounds.Dy())}, nil
}

// The standard decoder verifies pixel data, chunk ordering and checksums,
// but may skip animation chunks. Walk only chunk boundaries, never payloads.
func onePNG(data []byte) bool {
	if !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return false
	}
	for data = data[8:]; len(data) >= 12; {
		size := binary.BigEndian.Uint32(data)
		if uint64(size) > uint64(len(data)-12) {
			return false
		}
		kind := string(data[4:8])
		data = data[12+int(size):]
		switch kind {
		case "acTL", "fcTL", "fdAT":
			return false
		case "IEND":
			return len(data) == 0
		}
	}
	return false
}
