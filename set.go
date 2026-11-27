package immut

import (
	"cmp"
	"hash/maphash"
	"iter"
)

// Set is an immutable set.
// The set is based on the Compressed Hash-Array Mapped Prefix-tree (CHAMP) data structure.
// All operations are thread-safe.
type Set[V cmp.Ordered] Map[V, struct{}]

// NewSet creates a [Set].
func NewSet[V cmp.Ordered]() Set[V] {
	return Set[V]{
		hashSeed: maphash.MakeSeed(),
	}
}

// Has returns true if the set contains the value, and returns false if it does not.
func (s Set[V]) Has(value V) bool {
	if s.size == 0 {
		return false
	}
	_, exists := s.root.Get(value, s.hashSeed)
	return exists
}

// Insert inserts the value into the set.
// If the value does not exist, returns a copy of the set without mutating the original.
// If the value already exists, returns this set without mutating.
func (s Set[V]) Insert(value V) Set[V] {
	seed := s.hashSeed
	if seed == (maphash.Seed{}) {
		seed = maphash.MakeSeed()
	}

	newRoot, inserted := s.root.InsertIfAbsent(value, struct{}{}, seed)
	if !inserted {
		return s
	}

	return Set[V]{
		hashSeed: seed,
		size:     s.size + 1,
		root:     newRoot,
	}
}

// Delete removes the value from the set.
// If the value exists, returns a copy of the set without mutating the original.
// If the value doesn't exist, returns this set without mutating.
func (s Set[V]) Delete(value V) Set[V] {
	if s.size == 0 {
		return s
	}

	newRoot, deleted := s.root.Delete(value, s.hashSeed)
	if !deleted {
		return s
	}

	return Set[V]{
		hashSeed: s.hashSeed,
		size:     s.size - 1,
		root:     newRoot,
	}
}

// Len returns the number of items in this set.
func (s Set[V]) Len() int {
	return s.size
}

// Values iterates the values in the set.
func (s Set[V]) Values() iter.Seq[V] {
	return func(yield func(V) bool) {
		s.root.TraverseKeys(yield)
	}
}
