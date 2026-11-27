package immut_test

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/kaschnit/immut"
)

var (
	benchSizes     = []int{10, 100, 1_000, 10_000, 100_000}
	benchFullSizes = []int{10, 100, 1_000, 10_000, 100_000, 500_000}
)

func generateStringKeys(count int, prefix string) []string {
	keys := make([]string, count)
	for i := range count {
		keys[i] = fmt.Sprintf("%s-%06d", prefix, i)
	}
	return keys
}

func generateIntKeys(count, offset int) []int {
	keys := make([]int, count)
	for i := range count {
		keys[i] = offset + i
	}
	return keys
}

func shuffledCopy[T any](src []T) []T {
	dst := make([]T, len(src))
	copy(dst, src)
	rng := rand.New(rand.NewPCG(1, 2))
	rng.Shuffle(len(dst), func(i, j int) {
		dst[i], dst[j] = dst[j], dst[i]
	})
	return dst
}

func BenchmarkMap_Build(b *testing.B) {
	for _, size := range benchSizes {
		strKeys := generateStringKeys(size, "key-structured-prefix-vector")
		b.Run(fmt.Sprintf("String/Size-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				m := immut.NewMap[string, int]()
				for j, key := range strKeys {
					m = m.Set(key, j)
				}
				_ = m.Len()
			}
		})

		intKeys := generateIntKeys(size, 0)
		b.Run(fmt.Sprintf("Int/Size-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				m := immut.NewMap[int, int]()
				for j, key := range intKeys {
					m = m.Set(key, j)
				}
				_ = m.Len()
			}
		})
	}
}

func BenchmarkMap_Set_Insert(b *testing.B) {
	const extraCount = 1024

	for _, size := range benchFullSizes {
		strKeys := generateStringKeys(size, "key-structured-prefix-vector")
		strExtra := generateStringKeys(extraCount, "new-key-structured-prefix-vector")
		strMap := immut.NewMap[string, int]()
		for j, key := range strKeys {
			strMap = strMap.Set(key, j)
		}

		b.Run(fmt.Sprintf("String/Size-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			idx := 0
			for b.Loop() {
				m := strMap.Set(strExtra[idx&(extraCount-1)], idx)
				_ = m.Len()
				idx++
			}
		})

		intKeys := generateIntKeys(size, 0)
		intExtra := generateIntKeys(extraCount, size+1)
		intMap := immut.NewMap[int, int]()
		for j, key := range intKeys {
			intMap = intMap.Set(key, j)
		}

		b.Run(fmt.Sprintf("Int/Size-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			idx := 0
			for b.Loop() {
				m := intMap.Set(intExtra[idx&(extraCount-1)], idx)
				_ = m.Len()
				idx++
			}
		})
	}
}

func BenchmarkMap_Set_Overwrite(b *testing.B) {
	for _, size := range benchFullSizes {
		strKeys := generateStringKeys(size, "key-structured-prefix-vector")
		strMap := immut.NewMap[string, int]()
		for j, key := range strKeys {
			strMap = strMap.Set(key, j)
		}
		strOrder := shuffledCopy(strKeys)

		b.Run(fmt.Sprintf("String/Size-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			idx := 0
			for b.Loop() {
				m := strMap.Set(strOrder[idx%size], idx)
				_ = m.Len()
				idx++
			}
		})

		intKeys := generateIntKeys(size, 0)
		intMap := immut.NewMap[int, int]()
		for j, key := range intKeys {
			intMap = intMap.Set(key, j)
		}
		intOrder := shuffledCopy(intKeys)

		b.Run(fmt.Sprintf("Int/Size-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			idx := 0
			for b.Loop() {
				m := intMap.Set(intOrder[idx%size], idx)
				_ = m.Len()
				idx++
			}
		})
	}
}

func BenchmarkMap_Get_Hit(b *testing.B) {
	for _, size := range benchFullSizes {
		strKeys := generateStringKeys(size, "key-structured-prefix-vector")
		strMap := immut.NewMap[string, int]()
		for j, key := range strKeys {
			strMap = strMap.Set(key, j)
		}
		strOrder := shuffledCopy(strKeys)

		b.Run(fmt.Sprintf("String/Size-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			idx := 0
			for b.Loop() {
				_, _ = strMap.Get(strOrder[idx%size])
				idx++
			}
		})

		intKeys := generateIntKeys(size, 0)
		intMap := immut.NewMap[int, int]()
		for j, key := range intKeys {
			intMap = intMap.Set(key, j)
		}
		intOrder := shuffledCopy(intKeys)

		b.Run(fmt.Sprintf("Int/Size-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			idx := 0
			for b.Loop() {
				_, _ = intMap.Get(intOrder[idx%size])
				idx++
			}
		})
	}
}

func BenchmarkMap_Get_Miss(b *testing.B) {
	const missCount = 1024

	for _, size := range benchFullSizes {
		strKeys := generateStringKeys(size, "key-structured-prefix-vector")
		strMiss := generateStringKeys(missCount, "missing-key-prefix-vector")
		strMap := immut.NewMap[string, int]()
		for j, key := range strKeys {
			strMap = strMap.Set(key, j)
		}

		b.Run(fmt.Sprintf("String/Size-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			idx := 0
			for b.Loop() {
				_, _ = strMap.Get(strMiss[idx&(missCount-1)])
				idx++
			}
		})

		intKeys := generateIntKeys(size, 0)
		intMiss := generateIntKeys(missCount, size+1)
		intMap := immut.NewMap[int, int]()
		for j, key := range intKeys {
			intMap = intMap.Set(key, j)
		}

		b.Run(fmt.Sprintf("Int/Size-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			idx := 0
			for b.Loop() {
				_, _ = intMap.Get(intMiss[idx&(missCount-1)])
				idx++
			}
		})
	}
}

func BenchmarkMap_Delete_Hit(b *testing.B) {
	for _, size := range benchFullSizes {
		strKeys := generateStringKeys(size, "key-structured-prefix-vector")
		strMap := immut.NewMap[string, int]()
		for j, key := range strKeys {
			strMap = strMap.Set(key, j)
		}
		strOrder := shuffledCopy(strKeys)

		b.Run(fmt.Sprintf("String/Size-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			idx := 0
			for b.Loop() {
				m := strMap.Delete(strOrder[idx%size])
				_ = m.Len()
				idx++
			}
		})

		intKeys := generateIntKeys(size, 0)
		intMap := immut.NewMap[int, int]()
		for j, key := range intKeys {
			intMap = intMap.Set(key, j)
		}
		intOrder := shuffledCopy(intKeys)

		b.Run(fmt.Sprintf("Int/Size-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			idx := 0
			for b.Loop() {
				m := intMap.Delete(intOrder[idx%size])
				_ = m.Len()
				idx++
			}
		})
	}
}

func BenchmarkMap_Delete_Miss(b *testing.B) {
	const missCount = 1024

	for _, size := range benchFullSizes {
		strKeys := generateStringKeys(size, "key-structured-prefix-vector")
		strMiss := generateStringKeys(missCount, "missing-key-prefix-vector")
		strMap := immut.NewMap[string, int]()
		for j, key := range strKeys {
			strMap = strMap.Set(key, j)
		}

		b.Run(fmt.Sprintf("String/Size-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			idx := 0
			for b.Loop() {
				m := strMap.Delete(strMiss[idx&(missCount-1)])
				_ = m.Len()
				idx++
			}
		})
	}
}

func BenchmarkMap_Delete_Drain(b *testing.B) {
	for _, size := range benchSizes {
		intKeys := generateIntKeys(size, 0)
		baseMap := immut.NewMap[int, int]()
		for j, key := range intKeys {
			baseMap = baseMap.Set(key, j)
		}
		deleteOrder := shuffledCopy(intKeys)

		b.Run(fmt.Sprintf("Int/Size-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				m := baseMap
				for _, key := range deleteOrder {
					m = m.Delete(key)
				}
				_ = m.Len()
			}
		})
	}
}

func BenchmarkMap_Iter_All(b *testing.B) {
	for _, size := range benchSizes {
		intKeys := generateIntKeys(size, 0)
		m := immut.NewMap[int, int]()
		for j, key := range intKeys {
			m = m.Set(key, j)
		}

		b.Run(fmt.Sprintf("Int/Size-%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				sum := 0
				for k, v := range m.All() {
					sum += k + v
				}
				_ = sum
			}
		})
	}
}
