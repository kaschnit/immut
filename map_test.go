package immut_test

import (
	"fmt"
	"maps"
	"slices"
	"sync"
	"testing"

	"github.com/kaschnit/immut"
	"github.com/stretchr/testify/assert"
)

func TestMap_ZeroValue(t *testing.T) {
	var m immut.Map[string, int]

	assert.Equal(t, 0, m.Len())
	_, found := m.Get("foo")
	assert.False(t, found)
	assert.Equal(t, m, m.Delete("foo"))
	assert.Empty(t, maps.Collect(m.All()))
	assert.Empty(t, slices.Collect(m.Keys()))
	assert.Empty(t, slices.Collect(m.Values()))

	m2 := m.Set("foo", 42)
	assert.Equal(t, 0, m.Len())
	_, found = m.Get("foo")
	assert.False(t, found)

	assert.Equal(t, 1, m2.Len())
	val, found := m2.Get("foo")
	assert.True(t, found)
	assert.Equal(t, 42, val)
}

func TestMap_BasicCRUDAndImmutability(t *testing.T) {
	m1 := immut.NewMap[string, int]()
	assert.Equal(t, 0, m1.Len())

	// Get on empty map.
	_, found := m1.Get("foo")
	assert.False(t, found)

	// Set returns a new map, leaves original unchanged.
	m2 := m1.Set("foo", 42)
	_, found = m1.Get("foo")
	assert.False(t, found, "mutation leak: original map was altered after Set")
	assert.Equal(t, 0, m1.Len())
	assert.Equal(t, 1, m2.Len())

	val, found := m2.Get("foo")
	assert.True(t, found)
	assert.Equal(t, 42, val)

	// Overwrite returns a new map, retains historical snapshot.
	m3 := m2.Set("foo", 100)
	valM2, _ := m2.Get("foo")
	valM3, _ := m3.Get("foo")
	assert.Equal(t, 42, valM2)
	assert.Equal(t, 100, valM3)
	assert.Equal(t, 1, m2.Len())
	assert.Equal(t, 1, m3.Len())

	// Delete missing key from non-empty map returns identical map.
	assert.Equal(t, m3, m3.Delete("non-existent"))

	// Delete leaves historical snapshots isolated and restores canonical empty state.
	m4 := m3.Delete("foo")
	_, found = m4.Get("foo")
	assert.False(t, found)
	assert.Equal(t, 0, m4.Len())
	assert.Equal(t, m1, m4, "emptied map should be canonically equal to initial empty map")

	valM3, found = m3.Get("foo")
	assert.True(t, found, "mutation leak: key was deleted from historical snapshot")
	assert.Equal(t, 100, valM3)
	assert.Equal(t, 1, m3.Len())

	// Delete missing key from empty map returns identical map.
	assert.Equal(t, m4, m4.Delete("non-existent"))
}

func TestMap_ZeroValueEntries(t *testing.T) {
	mInt := immut.NewMap[string, int]().Set("zero", 0)
	val, found := mInt.Get("zero")
	assert.True(t, found)
	assert.Equal(t, 0, val)

	mStr := immut.NewMap[string, string]().Set("empty", "")
	strVal, strFound := mStr.Get("empty")
	assert.True(t, strFound)
	assert.Equal(t, "", strVal)
}

func TestMap_LargeInsertOverwriteDeleteAndSnapshots(t *testing.T) {
	const count = 2000

	m := immut.NewMap[int, int]()
	snapshots := make([]immut.Map[int, int], count)

	// Insert keys and capture snapshots.
	for i := range count {
		m = m.Set(i, i*10)
		snapshots[i] = m
	}

	for i := range count {
		assert.Equal(t, i+1, snapshots[i].Len())

		val, found := snapshots[i].Get(i)
		assert.True(t, found)
		assert.Equal(t, i*10, val)

		_, foundNext := snapshots[i].Get(i + 1)
		assert.False(t, foundNext, "snapshot %d leaked future key %d", i, i+1)
	}

	// Verify iteration on a multi-level tree.
	collected := maps.Collect(m.All())
	assert.Len(t, collected, count)
	for i := range count {
		assert.Equal(t, i*10, collected[i])
	}

	// Overwrite every even key; Len must remain unchanged and prior snapshot must keep old values.
	mBeforeOverwrite := m
	for i := 0; i < count; i += 2 {
		m = m.Set(i, i*100)
	}
	assert.Equal(t, count, m.Len())
	for i := range count {
		want := i * 10
		if i%2 == 0 {
			want = i * 100
		}
		got, found := m.Get(i)
		assert.True(t, found)
		assert.Equal(t, want, got)

		oldGot, oldFound := mBeforeOverwrite.Get(i)
		assert.True(t, oldFound)
		assert.Equal(t, i*10, oldGot)
	}

	// Delete odd keys first, then even keys; verify remaining keys and snapshot isolation.
	mBeforeDelete := m
	for i := 1; i < count; i += 2 {
		m = m.Delete(i)
	}
	assert.Equal(t, count/2, m.Len())
	for i := range count {
		got, found := m.Get(i)
		if i%2 == 0 {
			assert.True(t, found)
			assert.Equal(t, i*100, got)
		} else {
			assert.False(t, found)
		}
	}

	// Delete all remaining keys.
	for i := 0; i < count; i += 2 {
		m = m.Delete(i)
	}
	assert.Equal(t, 0, m.Len())
	assert.Empty(t, maps.Collect(m.All()))
	assert.Equal(t, count, mBeforeDelete.Len())
}

func TestMap_Iterators(t *testing.T) {
	t.Run("empty map yields nothing", func(t *testing.T) {
		m := immut.NewMap[string, int]()
		assert.Empty(t, maps.Collect(m.All()))
		assert.Empty(t, slices.Collect(m.Keys()))
		assert.Empty(t, slices.Collect(m.Values()))
	})

	t.Run("iterates all entries, keys, and values", func(t *testing.T) {
		m := immut.NewMap[string, string]().
			Set("A", "Apple").
			Set("B", "Banana").
			Set("C", "Cherry")

		assert.Equal(t, map[string]string{
			"A": "Apple",
			"B": "Banana",
			"C": "Cherry",
		}, maps.Collect(m.All()))
		assert.ElementsMatch(t, []string{"A", "B", "C"}, slices.Collect(m.Keys()))
		assert.ElementsMatch(t, []string{"Apple", "Banana", "Cherry"}, slices.Collect(m.Values()))
	})

	t.Run("early termination stops immediately across multi-level tree", func(t *testing.T) {
		m := immut.NewMap[int, int]()
		for i := range 200 {
			m = m.Set(i, i*2)
		}

		allCount := 0
		for range m.All() {
			allCount++
			if allCount == 5 {
				break
			}
		}
		assert.Equal(t, 5, allCount)

		keyCount := 0
		for range m.Keys() {
			keyCount++
			if keyCount == 5 {
				break
			}
		}
		assert.Equal(t, 5, keyCount)

		valCount := 0
		for range m.Values() {
			valCount++
			if valCount == 5 {
				break
			}
		}
		assert.Equal(t, 5, valCount)
	})
}

func TestMap_ConcurrentReadsAndIsolatedWrites(t *testing.T) {
	const itemCount = 500
	const numWorkers = 20

	baseline := immut.NewMap[string, int]()
	for i := range itemCount {
		baseline = baseline.Set(fmt.Sprintf("key-%d", i), i*10)
	}

	var wg sync.WaitGroup

	// Concurrent readers on shared baseline.
	for w := range numWorkers {
		wg.Go(func() {
			for i := range itemCount {
				targetKey := fmt.Sprintf("key-%d", i)
				val, found := baseline.Get(targetKey)
				assert.True(t, found, "worker %d lost key %s", w, targetKey)
				assert.Equal(t, i*10, val)
			}
		})
	}

	// Concurrent iterators on shared baseline.
	for range 5 {
		wg.Go(func() {
			for range 10 {
				localCount := 0
				for k := range baseline.All() {
					localCount++
					assert.NotEmpty(t, k)
				}
				assert.Equal(t, itemCount, localCount)
			}
		})
	}

	// Concurrent isolated mutators deriving independent maps from shared baseline.
	for w := range numWorkers {
		wg.Go(func() {
			local := baseline

			for i := range 50 {
				local = local.Set(fmt.Sprintf("worker-%d-private-%d", w, i), w)
			}
			for i := range 50 {
				local = local.Delete(fmt.Sprintf("key-%d", i))
			}

			for i := range 50 {
				val, found := local.Get(fmt.Sprintf("worker-%d-private-%d", w, i))
				assert.True(t, found)
				assert.Equal(t, w, val)

				_, found = local.Get(fmt.Sprintf("key-%d", i))
				assert.False(t, found)
			}

			// Verify baseline was not mutated.
			for i := range 50 {
				_, found := baseline.Get(fmt.Sprintf("worker-%d-private-%d", w, i))
				assert.False(t, found, "private worker key leaked into baseline")

				val, found := baseline.Get(fmt.Sprintf("key-%d", i))
				assert.True(t, found, "baseline key was deleted by worker")
				assert.Equal(t, i*10, val)
			}
		})
	}

	wg.Wait()
}
