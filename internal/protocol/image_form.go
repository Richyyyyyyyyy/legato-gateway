package protocol

import (
	"bytes"
	"encoding/base64"
	"regexp"
	"unicode/utf8"
)

// A deliberately narrow wire grammar. No nested forms, folded headers,
// transfer encoding, continuation parameters or alternate filenames.
var (
	formType    = regexp.MustCompile(`^(?i:multipart/form-data);[ \t]*(?i:boundary)=(?:"([a-zA-Z0-9_-]{1,70})"|([a-zA-Z0-9_-]{1,70}))$`)
	disposition = regexp.MustCompile(`(?i)^[ \t]*form-data;[ \t]*name="([^"\\\x00-\x1f\x7f]{1,128})"(?:;[ \t]*filename="([^"\\/\x00-\x1f\x7f]{1,255})")?$`)
)

// ImageForm normalizes the approved fields before admission. The exact
// original PNG is carried inline. Neither the filename nor a random MIME
// boundary enters the operation identity or the outbound payload.
func (s RequestSpec) ImageForm(raw []byte, contentType string) (Input, []byte, error) {
	if s.Image == nil || !s.Image.Multipart || s.Image.Source == "" || len(raw) > MaxBody || len(contentType) > 128 {
		return Input{}, nil, ErrInvalid
	}
	match := formType.FindStringSubmatch(contentType)
	if match == nil {
		return Input{}, nil, ErrInvalid
	}
	boundary := []byte("--" + match[1] + match[2])
	o, ok := s.imageFormFields(raw, boundary)
	if !ok {
		return Input{}, nil, ErrInvalid
	}
	in, err := s.parseImage(o)
	if err != nil {
		return Input{}, nil, err
	}
	body, err := encode(o)
	if err != nil || len(body) > MaxBody {
		return Input{}, nil, ErrInvalid
	}
	return in, body, nil
}

func (s RequestSpec) imageFormFields(raw, boundary []byte) (object, bool) {
	rest, ok := bytes.CutPrefix(raw, boundary)
	if !ok {
		return nil, false
	}
	marker := append([]byte("\r\n"), boundary...)
	o := make(object, 5)
	for range 5 {
		if rest, ok = bytes.CutPrefix(rest, []byte("\r\n")); !ok {
			return nil, false
		}
		part, tail, found := bytes.Cut(rest, marker)
		if !found || !s.addImageField(o, part) {
			return nil, false
		}
		if bytes.Equal(tail, []byte("--\r\n")) {
			return o, true
		}
		rest = tail
	}
	return nil, false
}

func (s RequestSpec) addImageField(o object, part []byte) bool {
	header, data, ok := bytes.Cut(part, []byte("\r\n\r\n"))
	if !ok || len(header) > 1024 || !utf8.Valid(header) {
		return false
	}
	line, typ, hasType := bytes.Cut(header, []byte("\r\n"))
	name, params, ok := bytes.Cut(line, []byte(":"))
	if !ok || !asciiHeader(name, "Content-Disposition") {
		return false
	}
	fields := disposition.FindSubmatch(params)
	if fields == nil {
		return false
	}
	key := string(fields[1])
	if _, exists := o[key]; exists {
		return false
	}
	if key == s.Image.Source {
		return setImageFile(o, key, fields[2], typ, data)
	}
	if fields[2] != nil || hasType {
		return false
	}
	return s.setImageText(o, key, data)
}

// MIME header names and media types are ASCII even when a filename
// contains UTF-8. EqualFold alone also accepts Unicode equivalents.
func asciiHeader(value []byte, want string) bool {
	for _, b := range value {
		if b >= utf8.RuneSelf {
			return false
		}
	}
	return bytes.EqualFold(value, []byte(want))
}

func setImageFile(o object, key string, file, typ, data []byte) bool {
	if len(file) == 0 || len(file) > 255 || !asciiHeader(typ, "Content-Type: image/png") || base64.StdEncoding.EncodedLen(len(data)) > MaxBody {
		return false
	}
	return o.set(key, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(data)) == nil
}

func (s RequestSpec) setImageText(o object, key string, data []byte) bool {
	if len(data) > MaxQueryBytes || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return false
	}
	switch key {
	case s.Model, s.Content, s.Image.Size:
		return o.set(key, string(data)) == nil
	case s.Limit:
		return string(data) == "1" && o.set(key, 1) == nil
	}
	return false
}
