package immut_test

import (
	"slices"
	"testing"

	"github.com/kaschnit/immut"
	"github.com/stretchr/testify/assert"
)

func TestSet_ZeroValue(t *testing.T) {
	var s immut.Set[string]

	assert.Equal(t, 0, s.Len())
	assert.False(t, s.Has("foo"))
	assert.Equal(t, s, s.Delete("foo"))
	assert.Empty(t, slices.Collect(s.Values()))

	s2 := s.Insert("foo")
	assert.Equal(t, 0, s.Len())
	assert.False(t, s.Has("foo"))
	assert.Equal(t, 1, s2.Len())
	assert.True(t, s2.Has("foo"))
}

func TestSet_BasicCRUDAndImmutability(t *testing.T) {
	s1 := immut.NewSet[string]()
	assert.False(t, s1.Has("foo"))
	assert.Equal(t, 0, s1.Len())

	// Insert returns new set, original stays empty.
	s2 := s1.Insert("foo")
	assert.False(t, s1.Has("foo"))
	assert.Equal(t, 0, s1.Len())
	assert.True(t, s2.Has("foo"))
	assert.Equal(t, 1, s2.Len())

	// Re-inserting an existing value does not change size or mutate original.
	s3 := s2.Insert("foo")
	assert.True(t, s2.Has("foo"))
	assert.Equal(t, 1, s2.Len())
	assert.True(t, s3.Has("foo"))
	assert.Equal(t, 1, s3.Len())

	// Deleting a missing value from a non-empty set returns identical set.
	assert.Equal(t, s3, s3.Delete("non-existent"))

	// Deleting existing value leaves historical snapshots intact and restores canonical empty state.
	s4 := s3.Delete("foo")
	assert.False(t, s4.Has("foo"))
	assert.Equal(t, 0, s4.Len())
	assert.Equal(t, s1, s4, "emptied set should be canonically equal to initial empty set")
	assert.True(t, s3.Has("foo"))
	assert.Equal(t, 1, s3.Len())

	// Deleting a missing value from an empty set returns identical set.
	assert.Equal(t, s4, s4.Delete("non-existent"))
}

func TestSet_LargeInsertAndDelete(t *testing.T) {
	const count = 1000

	s := immut.NewSet[int]()
	for i := range count {
		s = s.Insert(i)
	}
	assert.Equal(t, count, s.Len())

	// Duplicate inserts leave length unchanged.
	for i := range 100 {
		s = s.Insert(i)
	}
	assert.Equal(t, count, s.Len())

	// Delete half; verify remaining elements and pre-delete snapshot.
	sBeforeDelete := s
	for i := 0; i < count; i += 2 {
		s = s.Delete(i)
	}
	assert.Equal(t, count/2, s.Len())
	assert.Equal(t, count, sBeforeDelete.Len())

	for i := range count {
		assert.Equal(t, i%2 != 0, s.Has(i))
		assert.True(t, sBeforeDelete.Has(i))
	}
	assert.Len(t, slices.Collect(s.Values()), count/2)
}

func TestSet_Iterators(t *testing.T) {
	t.Run("empty set yields nothing", func(t *testing.T) {
		s := immut.NewSet[string]()
		assert.Empty(t, slices.Collect(s.Values()))
	})

	t.Run("Values iterates all elements", func(t *testing.T) {
		s := immut.NewSet[string]().
			Insert("A").
			Insert("B").
			Insert("C")

		assert.Equal(t, []string{"A", "B", "C"}, slices.Sorted(s.Values()))
	})

	t.Run("early termination stops immediately across multi-level tree", func(t *testing.T) {
		s := immut.NewSet[int]()
		for i := range 200 {
			s = s.Insert(i)
		}

		count := 0
		for range s.Values() {
			count++
			if count == 5 {
				break
			}
		}
		assert.Equal(t, 5, count)
	})
}
