package protocol

import (
	"fmt"
	"strings"
	"testing"
)

func BenchmarkMessageRoundTrip(b *testing.B) {
	s := RequestSpec{Model: "model", Content: "messages", ContentType: "array", Limit: "limit", DefaultLimit: 8, Stream: "stream", Items: &TextItems{Actor: "role", Text: "content", Roles: []string{"user", "bot"}}}
	for _, tc := range []struct {
		label       string
		count, size int
	}{{"one", 1, 48}, {"typical", 1, 8192}, {"large", 1, 512 << 10}, {"many", 128, 4096}} {
		b.Run(tc.label, func(b *testing.B) {
			item := fmt.Sprintf(`{"role":"user","content":"%s"}`, strings.Repeat("a", tc.size))
			data := []byte(`{"model":"sample","messages":[` + strings.Repeat(item+",", tc.count-1) + item + `],"limit":24,"stream":true}`)
			b.ReportAllocs()
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				in, err := s.Parse(data)
				if err != nil {
					b.Fatal(err)
				}
				if reply, err := s.Build(in, "peer-a"); err != nil || len(reply) == 0 {
					b.Fatal(err)
				}
			}
		})
	}
}
