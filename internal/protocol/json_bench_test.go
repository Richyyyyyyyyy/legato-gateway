package protocol

import (
	"fmt"
	"strings"
	"testing"
)

func BenchmarkWideObject(b *testing.B) {
	for _, members := range []int{64, 4096, 65536} {
		var raw strings.Builder
		raw.WriteByte('{')
		for n := range members {
			if n != 0 {
				raw.WriteByte(',')
			}
			fmt.Fprintf(&raw, `"f%d":0`, n)
		}
		raw.WriteByte('}')
		data := []byte(raw.String())
		b.Run(fmt.Sprint(members), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				got, err := parseObject(data)
				if members <= 4096 && (err != nil || len(got) != members) || members == 65536 && err == nil {
					b.Fatal("incorrect member limit")
				}
			}
		})
	}
}
