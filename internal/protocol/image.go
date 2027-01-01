package protocol

import (
	"encoding/json/v2"
	"errors"
	"maps"
	"reflect"
	"strconv"
	"strings"

	"github.com/Richyyyyyyyyy/legato-gateway/internal/meter"
)

// ImageProfile binds a single PNG size. Source, when present, requires
// one PNG input. Only a paired multipart declaration accepts a form.
// A request can never select a URL or a second object.
type ImageProfile struct {
	Multipart optIn  `json:"multipart,omitzero"`
	Width     int64  `json:"width"`
	Height    int64  `json:"height"`
	Size      string `json:"size"`
	Created   string `json:"created"`
	Source    string `json:"source,omitempty"`
}

func (v ImageProfile) dimensions() string {
	return strconv.FormatInt(v.Width, 10) + "x" + strconv.FormatInt(v.Height, 10)
}

func (p Protocol) validateImage() error {
	s, r, v := p.Request, p.Response, p.Request.Image
	if !ValidPath(p.Path) || !p.Auth.valid() || p.Stream != nil || p.Discovery != nil {
		return errors.New("single images require a fixed synchronous operation")
	}
	if !s.validImageRequest() {
		return errors.New("invalid single-image request")
	}
	reply := ResponseSpec{Model: r.Model, Result: r.Result, Success: r.Success}
	if len(r.Success) > 0 || !reflect.DeepEqual(reply, r) || !lookupFields(r.Result, r.Model, v.Size, v.Created) ||
		p.Usage != (UsageSpec{Unit: "image", Mode: "measured", Path: p.Usage.Path}) || !fieldPattern.MatchString(p.Usage.Path) {
		return errors.New("single images require one measured output")
	}
	return nil
}

func (s RequestSpec) validImageRequest() bool {
	v := s.Image
	req := RequestSpec{Model: s.Model, Content: s.Content, ContentType: "single_png", Limit: s.Limit, DefaultLimit: 1, Image: v}
	keys := []string{s.Model, s.Content, s.Limit, v.Size}

	if v.Source != "" {
		keys = append(keys, v.Source)
	} else if v.Multipart {
		return false
	}
	return reflect.DeepEqual(req, s) && lookupFields(keys...) && min(v.Width, v.Height) >= 1 && max(v.Width, v.Height) <= maxImageEdge
}

func (c Connector) validateImage(p Protocol) error {
	if err := c.checkHeaders(); err != nil {
		return err
	}
	expected := Connector{Image: p.Request.Image, Path: c.Path, MeterTest: c.MeterTest, Auth: c.Auth}
	if p.Request.Image == nil || !ValidPath(c.Path) || !reflect.DeepEqual(expected, c) || c.MeterTest == nil || c.MeterTest.Expected == nil {
		return errors.New("image profile, direct output and meter test required")
	}
	o, err := scanObject(c.MeterTest.Observation, false)
	if err != nil {
		return ErrInvalid
	}
	u, ok := p.imageUnits(o)
	if !ok || u != *c.MeterTest.Expected {
		return errors.New("image observation disagrees with the approved size")
	}
	return nil
}

type imageInput struct {
	profile                        ImageProfile
	modelKey, contentKey, limitKey string
	model                          string
	size                           int
}

func (s RequestSpec) parseImage(o object) (Input, error) {
	v := s.Image
	model, text := stringValue(o[s.Model]), stringValue(o[s.Content])
	if model == "" || len(model) > 128 || strings.TrimSpace(text) == "" || len(text) > MaxQueryBytes || stringValue(o[v.Size]) != v.dimensions() {
		return Input{}, ErrInvalid
	}
	required := 3
	if n, ok := o[s.Limit]; ok {
		if string(n) != "1" {
			return Input{}, ErrInvalid
		}
		required++
	}
	if v.Source != "" {
		encoded, ok := strings.CutPrefix(stringValue(o[v.Source]), "data:image/png;base64,")
		if !ok {
			return Input{}, ErrInvalid
		}
		if _, err := measuredPNG(encoded); err != nil {
			return Input{}, ErrInvalid
		}
		required++
	}
	if len(o) != required {
		return Input{}, ErrInvalid
	}
	checked := &imageInput{*v, s.Model, s.Content, s.Limit, model, len(text)}
	return Input{Model: model, Limit: 1, ContentBytes: len(text), body: o, image: checked}, nil
}

func (c Connector) acceptsImage(s RequestSpec, in Input) bool {
	v := in.image
	return v != nil && c.Image != nil && s.Image != nil && *c.Image == v.profile && *s.Image == v.profile &&
		s.Model == v.modelKey && s.Content == v.contentKey && s.Limit == v.limitKey && in.Model == v.model &&
		in.Limit == 1 && in.ContentBytes == v.size && !in.Tools && !in.Streaming && !in.CallHistory
}

func (c Connector) buildImage(s RequestSpec, in Input, model string) ([]byte, error) {
	if !c.acceptsImage(s, in) || model == "" || len(model) > 128 || len(c.Rename) != 0 {
		return nil, ErrInvalid
	}
	// Only rewrite the model. No second image decode on the send path.
	body := maps.Clone(in.body)
	if err := body.set(s.Model, model); err != nil {
		return nil, err
	}
	raw, err := encode(body)
	if err != nil || len(raw) > MaxBody {
		return nil, ErrInvalid
	}
	return raw, nil
}

func (p Protocol) imageUnits(item object) (meter.Units, bool) {
	if len(item) != 1 {
		return meter.Units{}, false
	}
	got, err := measuredPNG(stringValue(item[p.Usage.Path]))
	v := p.Request.Image
	if err != nil || got.Width != v.Width || got.Height != v.Height {
		return meter.Units{}, false
	}
	return meter.Units{Image: got}, true
}

func (x Exchange) imageReply(raw []byte) (Result, error) {
	if !x.imageApproved || len(raw) > MaxResponse {
		return Result{}, ErrInvalid
	}
	o, err := scanObject(raw, false)
	if err != nil || !x.imageEnvelope(o) {
		return Result{}, ErrInvalid
	}
	var units meter.Units
	if !validObjects(o[x.Protocol.Response.Result], 1, func(item object) bool {
		var valid bool
		units, valid = x.Protocol.imageUnits(item)
		return valid
	}) || !units.SingleImage() {
		return Result{}, ErrInvalid
	}
	final, err := encode(o)
	if err != nil || len(final) > MaxResponse {
		return Result{}, ErrInvalid
	}
	return Result{final: final, requireVerified: true, Evidence: meter.Evidence{State: meter.Verified, Units: units}}, nil
}

func (x Exchange) imageEnvelope(o object) bool {
	v, r := x.Protocol.Request.Image, x.Protocol.Response
	var created int64
	if json.Unmarshal(o[v.Created], &created) != nil || created < 1 || created > 253402300799 || !x.model(o, false) {
		return false
	}
	for k := range o {
		switch k {
		case r.Model, r.Result, v.Created:
		case v.Size:
			if stringValue(o[k]) != v.dimensions() {
				return false
			}
		default:
			return false
		}
	}
	return true
}
