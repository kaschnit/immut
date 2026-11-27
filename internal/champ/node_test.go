package champ

import (
	"cmp"
	"math/bits"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mapHasher[K comparable] map[K]uint64

func (h mapHasher[K]) hash(key K) uint64 {
	return h[key]
}

// assertCanonicalInvariants recursively validates all CHAMP structural invariants.
func assertCanonicalInvariants[K cmp.Ordered, V any](t *testing.T, node *KVNode[K, V], depth int) {
	t.Helper()

	if depth == maxDepth {
		assert.Zero(t, node.entryMap, "collision node at maxDepth must have entryMap == 0")
		assert.Zero(t, node.childMap, "collision node at maxDepth must have childMap == 0")
		assert.Empty(t, node.children, "collision node at maxDepth must have no children")
		assert.GreaterOrEqual(t, len(node.entries), 2, "collision node at maxDepth must have at least 2 entries")
		for i := 1; i < len(node.entries); i++ {
			assert.Less(t, node.entries[i-1].key, node.entries[i].key, "collision node entries must be strictly sorted")
		}
		return
	}

	assert.Zero(t, node.entryMap&node.childMap, "entryMap and childMap must be disjoint at depth %d", depth)
	assert.Len(t, node.entries, bits.OnesCount32(node.entryMap), "entries length must match entryMap popcount at depth %d", depth)
	assert.Len(t, node.children, bits.OnesCount32(node.childMap), "children length must match childMap popcount at depth %d", depth)

	if depth == 12 {
		// Depth 12 only consumes the top 4 bits of the 64-bit hash (values 0..15).
		assert.Zero(t, node.entryMap&^uint32(0xFFFF), "depth 12 entryMap must only use bits 0..15")
		assert.Zero(t, node.childMap&^uint32(0xFFFF), "depth 12 childMap must only use bits 0..15")
	}

	if depth > 0 {
		assert.NotZero(t, len(node.entries)+len(node.children), "non-root node at depth %d must not be empty", depth)
		assert.False(t, len(node.entries) == 1 && len(node.children) == 0,
			"non-root node at depth %d with 1 entry and 0 children must have been collapsed", depth)
	}

	for _, child := range node.children {
		require.NotNil(t, child, "child pointer at depth %d must not be nil", depth)
		assertCanonicalInvariants(t, child, depth+1)
	}
}

func TestGetBitmapPos(t *testing.T) {
	// Construct a hash with distinct 5-bit chunks at every level (0..11) and 4-bit chunk at level 12.
	var hash uint64
	expected := []uint32{
		3, 17, 0, 31, 12, 5, 29, 8, 19, 1, 24, 14, // depths 0..11 (5 bits each)
		11, // depth 12 (top 4 bits: 0..15)
	}
	for depth, val := range expected {
		hash |= uint64(val) << (depth * branchingFactorBits)
	}

	for depth, val := range expected {
		assert.Equal(t, uint32(1)<<val, getBitmapPos(hash, depth), "mismatch at depth %d", depth)
	}
}

func TestGetIndex(t *testing.T) {
	// Bits set at positions 1, 4, 7, 31.
	bitmap := uint32(1<<1 | 1<<4 | 1<<7 | 1<<31)

	assert.Equal(t, 0, getIndex(bitmap, 1<<0))
	assert.Equal(t, 0, getIndex(bitmap, 1<<1))
	assert.Equal(t, 1, getIndex(bitmap, 1<<4))
	assert.Equal(t, 2, getIndex(bitmap, 1<<7))
	assert.Equal(t, 3, getIndex(bitmap, 1<<31))
}

func TestKVNode_PartialHashCollisionAndCollapse(t *testing.T) {
	t.Run("lowest 5 bits distinguish keys at root without splitting", func(t *testing.T) {
		h := mapHasher[string]{
			"a": 0b00001,
			"b": 0b00010,
		}

		var root KVNode[string, int]
		root, isNew := insertRoot(&root, "a", 1, h.hash("a"), h, true)
		assert.True(t, isNew)
		root, isNew = insertRoot(&root, "b", 2, h.hash("b"), h, true)
		assert.True(t, isNew)

		assertCanonicalInvariants(t, &root, 0)
		assert.Len(t, root.entries, 2)
		assert.Empty(t, root.children)
	})

	t.Run("collision through depth 11 splits using top 4 bits at depth 12 and collapses back to root", func(t *testing.T) {
		const low60 uint64 = 0x0AAA_AAAA_AAAA_AAAA
		h := mapHasher[string]{
			"a": low60 | (uint64(0x3) << 60),
			"b": low60 | (uint64(0xC) << 60),
		}

		var root KVNode[string, int]
		r1, isNew := insertRoot(&root, "a", 1, h.hash("a"), h, true)
		assert.True(t, isNew)
		r2, isNew := insertRoot(&r1, "b", 2, h.hash("b"), h, true)
		assert.True(t, isNew)

		assertCanonicalInvariants(t, &r2, 0)

		// Walk down 12 levels; keys must diverge at depth 12, not reach maxDepth.
		curr := &r2
		for depth := range 12 {
			assert.Empty(t, curr.entries, "expected no entries at depth %d", depth)
			require.Len(t, curr.children, 1, "expected 1 child at depth %d", depth)
			curr = curr.children[0]
		}
		assert.Len(t, curr.entries, 2)
		assert.Empty(t, curr.children)
		assert.NotZero(t, curr.entryMap)

		val, found := r2.get("a", h.hash("a"), 0)
		assert.True(t, found)
		assert.Equal(t, 1, val)
		val, found = r2.get("b", h.hash("b"), 0)
		assert.True(t, found)
		assert.Equal(t, 2, val)

		// Deleting "b" must collapse the entire 12-level chain back to root.
		r3, deleted := r2.deleteRoot("b", h.hash("b"))
		assert.True(t, deleted)
		assertCanonicalInvariants(t, &r3, 0)
		assert.Len(t, r3.entries, 1)
		assert.Empty(t, r3.children)
		assert.Equal(t, r1, r3, "collapsed tree must be canonically equal to single-key tree")

		// Deleting "a" must produce an exact zero KVNode.
		r4, deleted := r3.deleteRoot("a", h.hash("a"))
		assert.True(t, deleted)
		assert.Equal(t, KVNode[string, int]{}, r4)
	})
}

func TestKVNode_FullHashCollisionMaxDepth(t *testing.T) {
	const collidingHash uint64 = 0xDEADBEEF_CAFEBABE
	h := mapHasher[string]{
		"a":       collidingHash,
		"b":       collidingHash,
		"c":       collidingHash,
		"missing": collidingHash,
	}

	var root KVNode[string, int]
	// Insert out of sorted order to verify collision node maintains sorted entries.
	r1, isNew := insertRoot(&root, "c", 3, collidingHash, h, true)
	assert.True(t, isNew)
	r2, isNew := insertRoot(&r1, "a", 1, collidingHash, h, true)
	assert.True(t, isNew)
	r3, isNew := insertRoot(&r2, "b", 2, collidingHash, h, true)
	assert.True(t, isNew)

	assertCanonicalInvariants(t, &r3, 0)

	// Walk down to maxDepth and verify collision node structure.
	curr := &r3
	for depth := range maxDepth {
		assert.Empty(t, curr.entries, "expected no entries at depth %d", depth)
		require.Len(t, curr.children, 1, "expected 1 child at depth %d", depth)
		curr = curr.children[0]
	}
	assert.Zero(t, curr.entryMap)
	assert.Zero(t, curr.childMap)
	assert.Equal(t, []kvEntry[string, int]{
		{key: "a", value: 1},
		{key: "b", value: 2},
		{key: "c", value: 3},
	}, curr.entries)

	// Get hits and miss with the same 64-bit hash.
	for k, want := range map[string]int{"a": 1, "b": 2, "c": 3} {
		got, found := r3.get(k, collidingHash, 0)
		assert.True(t, found)
		assert.Equal(t, want, got)
	}
	_, found := r3.get("missing", collidingHash, 0)
	assert.False(t, found)

	// Overwrite existing key inside collision node preserves previous snapshot.
	r4, isNew := insertRoot(&r3, "b", 20, collidingHash, h, true)
	assert.False(t, isNew)
	assertCanonicalInvariants(t, &r4, 0)

	// InsertIfAbsent on existing key inside collision node is a no-op.
	_, inserted := insertRoot(&r4, "b", 99, collidingHash, h, false)
	assert.False(t, inserted)

	vOld, _ := r3.get("b", collidingHash, 0)
	vNew, _ := r4.get("b", collidingHash, 0)
	assert.Equal(t, 2, vOld)
	assert.Equal(t, 20, vNew)

	// Traversal and early termination inside collision node.
	var traversedKeys []string
	var traversedVals []int
	r4.Traverse(func(k string, v int) bool {
		traversedKeys = append(traversedKeys, k)
		traversedVals = append(traversedVals, v)
		return true
	})
	assert.Equal(t, []string{"a", "b", "c"}, traversedKeys)
	assert.Equal(t, []int{1, 20, 3}, traversedVals)

	var onlyKeys []string
	r4.TraverseKeys(func(k string) bool {
		onlyKeys = append(onlyKeys, k)
		return len(onlyKeys) < 2
	})
	assert.Equal(t, []string{"a", "b"}, onlyKeys)

	var onlyVals []int
	r4.TraverseValues(func(v int) bool {
		onlyVals = append(onlyVals, v)
		return len(onlyVals) < 2
	})
	assert.Equal(t, []int{1, 20}, onlyVals)

	// Delete missing key with same 64-bit hash is a no-op.
	_, deleted := r4.deleteRoot("missing", collidingHash)
	assert.False(t, deleted)

	// Delete 1 of 3 keys: remains a 2-entry collision node at maxDepth.
	r5, deleted := r4.deleteRoot("b", collidingHash)
	assert.True(t, deleted)
	assertCanonicalInvariants(t, &r5, 0)
	_, found = r5.get("b", collidingHash, 0)
	assert.False(t, found)

	// Delete 2nd key: must collapse remaining key all the way from maxDepth back to root.
	r6, deleted := r5.deleteRoot("a", collidingHash)
	assert.True(t, deleted)
	assertCanonicalInvariants(t, &r6, 0)
	assert.Len(t, r6.entries, 1)
	assert.Empty(t, r6.children)
	assert.Equal(t, r1, r6, "collapsing collision node to 1 key must match single-key root")

	// Previous snapshot r4 still has all 3 keys intact.
	for k, want := range map[string]int{"a": 1, "b": 20, "c": 3} {
		got, ok := r4.get(k, collidingHash, 0)
		assert.True(t, ok)
		assert.Equal(t, want, got)
	}
}

func TestKVNode_CollapseStopsAtNonEmptyAncestor(t *testing.T) {
	// "a" and "b" have a full 64-bit collision.
	// "sibling" shares depth 0 bits with "a"/"b" but diverges at depth 1.
	const hashAB uint64 = 0x12345678_9ABCDEF0
	const hashSibling uint64 = (hashAB & 0b11111) | (0b00001 << 5)
	// Ensure depth-1 bits actually differ.
	require.NotEqual(t, getBitmapPos(hashAB, 1), getBitmapPos(hashSibling, 1))

	h := mapHasher[string]{
		"a":       hashAB,
		"b":       hashAB,
		"sibling": hashSibling,
	}

	var root KVNode[string, int]
	root, _ = insertRoot(&root, "a", 1, h.hash("a"), h, true)
	root, _ = insertRoot(&root, "b", 2, h.hash("b"), h, true)
	root, _ = insertRoot(&root, "sibling", 3, h.hash("sibling"), h, true)
	assertCanonicalInvariants(t, &root, 0)

	// Deleting "b" collapses "a" up to depth 1, where "sibling" lives, and stops there.
	afterDeleteB, deleted := root.deleteRoot("b", h.hash("b"))
	assert.True(t, deleted)
	assertCanonicalInvariants(t, &afterDeleteB, 0)
	assert.Empty(t, afterDeleteB.entries)
	require.Len(t, afterDeleteB.children, 1)
	assert.Len(t, afterDeleteB.children[0].entries, 2)
	assert.Empty(t, afterDeleteB.children[0].children)

	// Deleting "sibling" then collapses "a" the final step into root.
	afterDeleteSibling, deleted := afterDeleteB.deleteRoot("sibling", h.hash("sibling"))
	assert.True(t, deleted)
	assertCanonicalInvariants(t, &afterDeleteSibling, 0)
	assert.Len(t, afterDeleteSibling.entries, 1)
	assert.Empty(t, afterDeleteSibling.children)
}
