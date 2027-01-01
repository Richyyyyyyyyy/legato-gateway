package protocol

import (
	"bytes"
	"encoding/base64"
	"encoding/json/v2"
	"strings"
	"testing"
)

func formPair(t *testing.T) (Protocol, Connector) {
	t.Helper()
	p, c, _ := imageFixture(t, true)
	p.Request.Image.Multipart = true
	c.Image.Multipart = true
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(p); err != nil {
		t.Fatal(err)
	}
	return p, c
}

const formHeader = "multipart/form-data; boundary=example"

func editForm(data []byte) []byte {
	var b bytes.Buffer
	for _, pair := range [][2]string{{"name", "public"}, {"description", "树"}, {"objects", "1"}, {"canvas", "8x5"}} {
		b.WriteString("--example\r\nContent-Disposition: form-data; name=\"" + pair[0] + "\"\r\n\r\n" + pair[1] + "\r\n")
	}
	b.WriteString("--example\r\nContent-Disposition: form-data; name=\"original\"; filename=\"fixture.png\"\r\nContent-Type: image/png\r\n\r\n")
	b.Write(data)
	b.WriteString("\r\n--example--\r\n")
	return b.Bytes()
}

func TestFormApproval(t *testing.T) {
	p, c := formPair(t)
	old, local, _ := imageFixture(t, true)
	valid := samplePNG(t, 3, 4)
	b := editForm(valid)
	if c.Validate(old) == nil || local.Validate(p) == nil {
		t.Fatal("unpaired grant")
	}
	if _, _, err := old.Request.ImageForm(b, formHeader); err == nil {
		t.Fatal("legacy profile widened")
	}
	gen, _, _ := imageFixture(t, false)
	gen.Request.Image.Multipart = true
	if gen.Validate() == nil {
		t.Fatal("file without source")
	}
	for _, bad := range []string{"false", "1", "null"} {
		var profile ImageProfile
		if json.Unmarshal([]byte(`{"multipart":`+bad+"}"), &profile) == nil {
			t.Fatal("invalid opt-in")
		}
	}
}
func TestFormNormalization(t *testing.T) {
	p, c := formPair(t)
	_, local, _ := imageFixture(t, true)
	valid := samplePNG(t, 3, 4)
	b := editForm(valid)
	in, normalized, err := p.Request.ImageForm(b, formHeader)
	if err != nil || in.ContentBytes != 3 || in.Limit != 1 || in.Model != "public" {
		t.Fatal("missing request", err)
	}
	if _, err = local.Build(p.Request, in, "native"); err == nil {
		t.Fatal("legacy connector selected")
	}
	sent, err := c.Build(p.Request, in, "native")
	if err != nil || !bytes.Contains(sent, []byte(base64.StdEncoding.EncodeToString(valid))) || !bytes.Contains(sent, []byte(`"name":"native"`)) ||
		bytes.Contains(sent, []byte("fixture.png")) {
		t.Fatal("source or model lost", err)
	}
	if _, err = p.Request.Parse(normalized); err != nil {
		t.Fatal(err)
	}
	changed := bytes.ReplaceAll(b, []byte("example"), []byte("alternative"))
	changed = bytes.Replace(changed, []byte("fixture.png"), []byte("other.png"), 1)
	_, other, err := p.Request.ImageForm(changed, `multipart/form-data; boundary="alternative"`)
	if err != nil || !bytes.Equal(normalized, other) {
		t.Fatal("unstable projection", err)
	}
}

func TestFormRejectsAmbiguity(t *testing.T) {
	p, _ := formPair(t)
	good := editForm(samplePNG(t, 2, 2))
	reject := func(label string, b []byte, header string) {
		t.Helper()
		if _, body, e := p.Request.ImageForm(b, header); e == nil || body != nil {
			t.Fatal("accepted malformed form", label)
		}
	}
	for _, header := range []string{"", "application/json", "multipart/form-data", formHeader + ";boundary=example", formHeader + ";charset=utf-8", formHeader + strings.Repeat("x", 80)} {
		reject("type", good, header)
	}
	for _, v := range [][2]string{
		{"original", "original[]"}, {"original", "location"}, {"description", "name"}, {"name=\"canvas\"", "name=\"MASK\""},
		{"filename=\"fixture.png\"", "filename=\"\""}, {"fixture.png", "dir/file.png"}, {"filename=", "filename*="},
		{"Content-Type: image/png", "Content-Type: image/jpeg"}, {"Content-Type: image/png", "Content-Type: image/png\r\nContent-Type: image/png"},
		{"Content-Type: image/png", "Content-Transfer-Encoding: base64\r\nContent-Type: image/png"},
		{"Content-Disposition:", "Content-Disposition:" + strings.Repeat(" ", 1025)},
		{"8x5", "5x8"}, {"\r\n1\r\n", "\r\n01\r\n"}, {"\r\n1\r\n", "\r\n2\r\n"},
		{"树", " "}, {"树", "\xff"}, {"树", "\x00"}, {"树", strings.Repeat("x", MaxQueryBytes+1)},
		{"--example--", "--example\r\nContent-Disposition: form-data; name=\"original\"; filename=\"x.png\"\r\nContent-Type: image/png\r\n\r\nx\r\n--example--"},
	} {
		bad := bytes.Replace(good, []byte(v[0]), []byte(v[1]), 1)
		if bytes.Equal(good, bad) {
			t.Fatal("ineffective fixture", v[0])
		}
		reject(v[0], bad, formHeader)
	}
	for _, raw := range [][]byte{append([]byte("extra"), good...), append(bytes.Clone(good), 1), good[:len(good)-3], make([]byte, MaxBody+1),
		editForm([]byte("https://example.invalid")), editForm(insertPNGChunk(samplePNG(t, 2, 2), "acTL")), editForm(samplePNG(t, 2049, 1)),
		editForm(bytes.Repeat([]byte{'x'}, MaxBody*3/4)), editForm(append(samplePNG(t, 3, 4), 1))} {
		reject("body", raw, formHeader)
	}
}

func TestFormHeaderNamesAreASCII(t *testing.T) {
	p, _ := formPair(t)
	raw := editForm(samplePNG(t, 2, 2))
	original := []byte("Content-Disposition:")
	// Unicode case folding equates a long s with ASCII s. MIME field names
	// permit only ASCII tokens, regardless of the filename's encoding.
	bad := bytes.Replace(raw, original, []byte("Content-Di\u017Fposition:"), 1)
	if _, body, err := p.Request.ImageForm(bad, formHeader); err == nil || body != nil {
		t.Fatal("non-ASCII field name accepted")
	}
	mixed := bytes.ReplaceAll(raw, original, []byte("content-DISPOSITION:"))
	mixed = bytes.Replace(mixed, []byte("fixture.png"), []byte("树.png"), 1)
	_, a, err := p.Request.ImageForm(raw, formHeader)
	if err != nil {
		t.Fatal(err)
	}
	if _, b, err := p.Request.ImageForm(mixed, formHeader); err != nil || !bytes.Equal(a, b) {
		t.Fatal("ASCII name casing or UTF-8 filename changed the input", err)
	}
}
