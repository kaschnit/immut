package immut_test

import (
	"fmt"
	"testing"

	"github.com/kaschnit/immut"
)

func BenchmarkSet_Insert_Existing(b *testing.B) {
	for _, size := range benchSizes {
		keys := generateIntKeys(size, 0)
		s := immut.NewSet[int]()
		for _, key := range keys {
			s = s.Insert(key)
		}
		order := shuffledCopy(keys)

		b.Run(fmt.Sprintf("Int/Size-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			idx := 0
			for b.Loop() {
				next := s.Insert(order[idx%size])
				_ = next.Len()
				idx++
			}
		})
	}
}
