package champ

import (
	"cmp"
	"hash/maphash"
)

const (
	// maxDepth is the depth of terminal collision nodes in the CHAMP trie.
	// With a 64-bit hash and 5 bits per level:
	// - Depths 0..11 consume bits 0..59 (12 * 5 = 60 bits).
	// - Depth 12 consumes the remaining 4 bits (60..63).
	// - Depth 13 (maxDepth) is reached only on a full 64-bit hash collision.
	maxDepth = 13
)

type keyHasher[K comparable] interface {
	hash(K) uint64
}

type seedHasher[K comparable] struct {
	seed maphash.Seed
}

func (h seedHasher[K]) hash(key K) uint64 {
	return maphash.Comparable(h.seed, key)
}

// KVNode is a CHAMP key-value node with branching factor of 32.
//
// Nodes at max depth are treated as collision nodes. Collision nodes use the same KVNode struct
// but don't use typical CHAMP techniques; entries in collision nodes are just maintained in sorted
// order and not tracked in bitmaps. Collision nodes have no children.
type KVNode[K cmp.Ordered, V any] struct {
	// entryMap is a bitmap indicating which of the 32 entries exist.
	// A collision node always has entryMap==0.
	entryMap uint32
	// childMap is a bitmap indicating which of the 32 children exist.
	// A collision node always has childMap==0.
	childMap uint32
	// entries are the key-value pair data items this node contains.
	// A collision node keeps entries sorted without tracking in entryMap and always
	// has len(entries)>0.
	entries []kvEntry[K, V]
	// children are the child nodes of this node.
	// A collision node always has len(children)==0.
	children []*KVNode[K, V]
}

// Get gets the value associated with the key.
// Returns the value if found, and bool indicating whether it was found.
func (node *KVNode[K, V]) Get(key K, hashSeed maphash.Seed) (V, bool) {
	return node.get(key, maphash.Comparable(hashSeed, key), 0)
}

func (node *KVNode[K, V]) get(key K, hash uint64, depth int) (V, bool) {
	curr := node
	h := hash >> (depth * branchingFactorBits)

	for ; depth < maxDepth; depth++ {
		bitmapPos := uint32(1) << (h & branchingFactorBitsMask)

		if curr.entryMap&bitmapPos != 0 {
			index := getIndex(curr.entryMap, bitmapPos)
			if entry := curr.entries[index]; entry.key == key {
				return entry.value, true
			}

			var zero V
			return zero, false
		}

		if curr.childMap&bitmapPos != 0 {
			index := getIndex(curr.childMap, bitmapPos)
			curr = curr.children[index]
			h >>= branchingFactorBits
			continue
		}

		var zero V
		return zero, false
	}

	// Max depth: linear search collision node.
	for _, entry := range curr.entries {
		if entry.key == key {
			return entry.value, true
		}
	}

	var zero V
	return zero, false
}

// Insert associates the value with the key.
// Returns the new node that replaces this node after insertion, and bool that is true if
// the key is new (key did not already exist in the CHAMP).
func (node *KVNode[K, V]) Insert(key K, value V, hashSeed maphash.Seed) (KVNode[K, V], bool) {
	h := seedHasher[K]{seed: hashSeed}
	return insertRoot(node, key, value, h.hash(key), h, true)
}

// InsertIfAbsent associates the value with the key only if the key does not already exist.
// If the key already exists, it returns a zero KVNode and false without allocating.
func (node *KVNode[K, V]) InsertIfAbsent(key K, value V, hashSeed maphash.Seed) (KVNode[K, V], bool) {
	h := seedHasher[K]{seed: hashSeed}
	return insertRoot(node, key, value, h.hash(key), h, false)
}

// insertRoot handles depth 0 returning KVNode by value so the root node is never heap-allocated.
func insertRoot[K cmp.Ordered, V any, H keyHasher[K]](
	node *KVNode[K, V],
	key K,
	value V,
	hash uint64,
	hasher H,
	overwrite bool,
) (KVNode[K, V], bool) {
	bitmapPos := getBitmapPos(hash, 0)

	if node.entryMap&bitmapPos != 0 {
		entryIndex := getIndex(node.entryMap, bitmapPos)
		existingEntry := node.entries[entryIndex]
		if existingEntry.key == key {
			if !overwrite {
				return KVNode[K, V]{}, false
			}
			entries := make([]kvEntry[K, V], len(node.entries))
			copy(entries, node.entries)
			entries[entryIndex].value = value
			return KVNode[K, V]{
				entryMap: node.entryMap,
				childMap: node.childMap,
				children: node.children,
				entries:  entries,
			}, false
		}

		child := mergeTwoEntries(
			existingEntry, hasher.hash(existingEntry.key),
			kvEntry[K, V]{key: key, value: value}, hash,
			1,
		)

		newChildMap := node.childMap | bitmapPos
		childIndex := getIndex(newChildMap, bitmapPos)

		var newEntries []kvEntry[K, V]
		if len(node.entries) > 1 {
			newEntries = make([]kvEntry[K, V], len(node.entries)-1)
			copy(newEntries[:entryIndex], node.entries[:entryIndex])
			copy(newEntries[entryIndex:], node.entries[entryIndex+1:])
		}

		newChildren := make([]*KVNode[K, V], len(node.children)+1)
		copy(newChildren[:childIndex], node.children[:childIndex])
		copy(newChildren[childIndex+1:], node.children[childIndex:])
		newChildren[childIndex] = child

		return KVNode[K, V]{
			entryMap: node.entryMap & ^bitmapPos,
			childMap: newChildMap,
			entries:  newEntries,
			children: newChildren,
		}, true
	}

	if node.childMap&bitmapPos != 0 {
		childIndex := getIndex(node.childMap, bitmapPos)
		child, isNewKey := insertChild(node.children[childIndex], key, value, hash, hasher, 1, overwrite)
		if child == nil {
			return KVNode[K, V]{}, false
		}

		newChildren := make([]*KVNode[K, V], len(node.children))
		copy(newChildren, node.children)
		newChildren[childIndex] = child

		return KVNode[K, V]{
			entryMap: node.entryMap,
			childMap: node.childMap,
			entries:  node.entries,
			children: newChildren,
		}, isNewKey
	}

	entryIndex := getIndex(node.entryMap, bitmapPos)
	entries := make([]kvEntry[K, V], len(node.entries)+1)
	copy(entries[:entryIndex], node.entries[:entryIndex])
	entries[entryIndex] = kvEntry[K, V]{key: key, value: value}
	copy(entries[entryIndex+1:], node.entries[entryIndex:])

	return KVNode[K, V]{
		entryMap: node.entryMap | bitmapPos,
		childMap: node.childMap,
		entries:  entries,
		children: node.children,
	}, true
}

// insertChild handles depth >= 1 returning *KVNode directly to avoid intermediate struct copies
// and return nil with zero allocations on no-op InsertIfAbsent paths.
func insertChild[K cmp.Ordered, V any, H keyHasher[K]](
	node *KVNode[K, V],
	key K,
	value V,
	hash uint64,
	hasher H,
	depth int,
	overwrite bool,
) (*KVNode[K, V], bool) {
	if depth == maxDepth {
		// Max depth, do not use hashing here to avoid hash collision.
		// Check for existing entry to overwrite.
		for i := range node.entries {
			if node.entries[i].key == key {
				if !overwrite {
					return nil, false
				}
				entries := make([]kvEntry[K, V], len(node.entries))
				copy(entries, node.entries)
				entries[i].value = value
				return &KVNode[K, V]{
					entryMap: node.entryMap,
					childMap: node.childMap,
					children: node.children,
					entries:  entries,
				}, false
			}
		}

		// Add new entry.
		entryIndex := len(node.entries)
		for i := range node.entries {
			if node.entries[i].key > key {
				entryIndex = i
				break
			}
		}

		entries := make([]kvEntry[K, V], len(node.entries)+1)
		copy(entries[:entryIndex], node.entries[:entryIndex])
		entries[entryIndex] = kvEntry[K, V]{key: key, value: value}
		copy(entries[entryIndex+1:], node.entries[entryIndex:])

		return &KVNode[K, V]{
			entryMap: node.entryMap,
			childMap: node.childMap,
			children: node.children,
			entries:  entries,
		}, true
	}

	bitmapPos := getBitmapPos(hash, depth)

	// Check for entry.
	if node.entryMap&bitmapPos != 0 {
		entryIndex := getIndex(node.entryMap, bitmapPos)
		existingEntry := node.entries[entryIndex]
		if existingEntry.key == key {
			if !overwrite {
				return nil, false
			}
			// Overwrite entry (not a collision).
			entries := make([]kvEntry[K, V], len(node.entries))
			copy(entries, node.entries)
			entries[entryIndex].value = value
			return &KVNode[K, V]{
				entryMap: node.entryMap,
				childMap: node.childMap,
				children: node.children,
				entries:  entries,
			}, false
		}

		// Split existing entry into a child branch.
		child := mergeTwoEntries(
			existingEntry, hasher.hash(existingEntry.key),
			kvEntry[K, V]{key: key, value: value}, hash,
			depth+1,
		)

		newChildMap := node.childMap | bitmapPos
		childIndex := getIndex(newChildMap, bitmapPos)

		var newEntries []kvEntry[K, V]
		if len(node.entries) > 1 {
			newEntries = make([]kvEntry[K, V], len(node.entries)-1)
			copy(newEntries[:entryIndex], node.entries[:entryIndex])
			copy(newEntries[entryIndex:], node.entries[entryIndex+1:])
		}

		newChildren := make([]*KVNode[K, V], len(node.children)+1)
		copy(newChildren[:childIndex], node.children[:childIndex])
		copy(newChildren[childIndex+1:], node.children[childIndex:])
		newChildren[childIndex] = child

		return &KVNode[K, V]{
			entryMap: node.entryMap & ^bitmapPos,
			childMap: newChildMap,
			entries:  newEntries,
			children: newChildren,
		}, true
	}

	// Check for child.
	if node.childMap&bitmapPos != 0 {
		childIndex := getIndex(node.childMap, bitmapPos)
		child, isNewKey := insertChild(node.children[childIndex], key, value, hash, hasher, depth+1, overwrite)
		if child == nil {
			return nil, false
		}

		newChildren := make([]*KVNode[K, V], len(node.children))
		copy(newChildren, node.children)
		newChildren[childIndex] = child

		return &KVNode[K, V]{
			entryMap: node.entryMap,
			childMap: node.childMap,
			entries:  node.entries,
			children: newChildren,
		}, isNewKey
	}

	// Slot is completely empty: entries length increases by 1, children is shared.
	entryIndex := getIndex(node.entryMap, bitmapPos)
	entries := make([]kvEntry[K, V], len(node.entries)+1)
	copy(entries[:entryIndex], node.entries[:entryIndex])
	entries[entryIndex] = kvEntry[K, V]{key: key, value: value}
	copy(entries[entryIndex+1:], node.entries[entryIndex:])

	return &KVNode[K, V]{
		entryMap: node.entryMap | bitmapPos,
		childMap: node.childMap,
		entries:  entries,
		children: node.children,
	}, true
}

// mergeTwoEntries builds a canonical child subtree containing two distinct entries
// starting at depth, avoiding intermediate 1-element slice allocations and redundant re-hashing.
func mergeTwoEntries[K cmp.Ordered, V any](
	e1 kvEntry[K, V], h1 uint64,
	e2 kvEntry[K, V], h2 uint64,
	depth int,
) *KVNode[K, V] {
	if depth == maxDepth {
		if e1.key < e2.key {
			return &KVNode[K, V]{entries: []kvEntry[K, V]{e1, e2}}
		}
		return &KVNode[K, V]{entries: []kvEntry[K, V]{e2, e1}}
	}

	pos1 := getBitmapPos(h1, depth)
	pos2 := getBitmapPos(h2, depth)

	if pos1 != pos2 {
		entries := make([]kvEntry[K, V], 2)
		if pos1 < pos2 {
			entries[0] = e1
			entries[1] = e2
		} else {
			entries[0] = e2
			entries[1] = e1
		}
		return &KVNode[K, V]{
			entryMap: pos1 | pos2,
			entries:  entries,
		}
	}

	child := mergeTwoEntries(e1, h1, e2, h2, depth+1)
	return &KVNode[K, V]{
		childMap: pos1,
		children: []*KVNode[K, V]{child},
	}
}

// Delete deletes the key and its associated value from the map.
// Returns the new node that replaces this node after deletion, and bool that is true if
// anything was actually deleted.
func (node *KVNode[K, V]) Delete(key K, hashSeed maphash.Seed) (KVNode[K, V], bool) {
	return node.deleteRoot(key, maphash.Comparable(hashSeed, key))
}

func (node *KVNode[K, V]) deleteRoot(key K, hash uint64) (KVNode[K, V], bool) {
	bitmapPos := getBitmapPos(hash, 0)

	if node.entryMap&bitmapPos != 0 {
		entryIndex := getIndex(node.entryMap, bitmapPos)
		if node.entries[entryIndex].key != key {
			return KVNode[K, V]{}, false
		}

		var newEntries []kvEntry[K, V]
		if len(node.entries) > 1 {
			newEntries = make([]kvEntry[K, V], len(node.entries)-1)
			copy(newEntries[:entryIndex], node.entries[:entryIndex])
			copy(newEntries[entryIndex:], node.entries[entryIndex+1:])
		}

		return KVNode[K, V]{
			entryMap: node.entryMap & ^bitmapPos,
			childMap: node.childMap,
			entries:  newEntries,
			children: node.children,
		}, true
	}

	if node.childMap&bitmapPos != 0 {
		childIndex := getIndex(node.childMap, bitmapPos)

		child, deleted := node.children[childIndex].deleteChild(key, hash, 1)
		if !deleted {
			return KVNode[K, V]{}, false
		}

		if len(child.entries) == 1 && len(child.children) == 0 {
			entry := child.entries[0]

			var newChildren []*KVNode[K, V]
			if len(node.children) > 1 {
				newChildren = make([]*KVNode[K, V], len(node.children)-1)
				copy(newChildren[:childIndex], node.children[:childIndex])
				copy(newChildren[childIndex:], node.children[childIndex+1:])
			}

			newEntryMap := node.entryMap | bitmapPos
			entryIndex := getIndex(newEntryMap, bitmapPos)

			newEntries := make([]kvEntry[K, V], len(node.entries)+1)
			copy(newEntries[:entryIndex], node.entries[:entryIndex])
			newEntries[entryIndex] = entry
			copy(newEntries[entryIndex+1:], node.entries[entryIndex:])

			return KVNode[K, V]{
				entryMap: newEntryMap,
				childMap: node.childMap & ^bitmapPos,
				entries:  newEntries,
				children: newChildren,
			}, true
		}

		newChildren := make([]*KVNode[K, V], len(node.children))
		copy(newChildren, node.children)
		newChildren[childIndex] = child

		return KVNode[K, V]{
			entryMap: node.entryMap,
			childMap: node.childMap,
			entries:  node.entries,
			children: newChildren,
		}, true
	}

	return KVNode[K, V]{}, false
}

func (node *KVNode[K, V]) deleteChild(key K, hash uint64, depth int) (*KVNode[K, V], bool) {
	if depth == maxDepth {
		for i := range node.entries {
			if node.entries[i].key == key {
				if len(node.entries) == 1 {
					return nil, true
				}
				newEntries := make([]kvEntry[K, V], len(node.entries)-1)
				copy(newEntries[:i], node.entries[:i])
				copy(newEntries[i:], node.entries[i+1:])

				return &KVNode[K, V]{
					entryMap: node.entryMap,
					childMap: node.childMap,
					entries:  newEntries,
					children: node.children,
				}, true
			}
		}

		return nil, false
	}

	bitmapPos := getBitmapPos(hash, depth)

	if node.entryMap&bitmapPos != 0 {
		entryIndex := getIndex(node.entryMap, bitmapPos)
		if node.entries[entryIndex].key != key {
			return nil, false // Hash collision but different key: item doesn't exist
		}

		var newEntries []kvEntry[K, V]
		if len(node.entries) > 1 {
			newEntries = make([]kvEntry[K, V], len(node.entries)-1)
			copy(newEntries[:entryIndex], node.entries[:entryIndex])
			copy(newEntries[entryIndex:], node.entries[entryIndex+1:])
		}

		return &KVNode[K, V]{
			entryMap: node.entryMap & ^bitmapPos,
			childMap: node.childMap,
			entries:  newEntries,
			children: node.children,
		}, true
	}

	if node.childMap&bitmapPos != 0 {
		childIndex := getIndex(node.childMap, bitmapPos)

		child, deleted := node.children[childIndex].deleteChild(key, hash, depth+1)
		if !deleted {
			return nil, false
		}

		if len(child.entries) == 1 && len(child.children) == 0 {
			// Child only has one item remaining, can be collapsed.
			// Child can never reach 0 entries, because it gets created at 2 and collapsed at 1.
			// Check the entries length, not the entryMap 1 count, to cover full hash collisions.
			entry := child.entries[0]

			// Remove the child pointer.
			var newChildren []*KVNode[K, V]
			if len(node.children) > 1 {
				newChildren = make([]*KVNode[K, V], len(node.children)-1)
				copy(newChildren[:childIndex], node.children[:childIndex])
				copy(newChildren[childIndex:], node.children[childIndex+1:])
			}

			// Add the collapsed leaf entry.
			newEntryMap := node.entryMap | bitmapPos
			entryIndex := getIndex(newEntryMap, bitmapPos)

			newEntries := make([]kvEntry[K, V], len(node.entries)+1)
			copy(newEntries[:entryIndex], node.entries[:entryIndex])
			newEntries[entryIndex] = entry
			copy(newEntries[entryIndex+1:], node.entries[entryIndex:])

			return &KVNode[K, V]{
				entryMap: newEntryMap,
				childMap: node.childMap & ^bitmapPos,
				entries:  newEntries,
				children: newChildren,
			}, true
		}

		newChildren := make([]*KVNode[K, V], len(node.children))
		copy(newChildren, node.children)
		newChildren[childIndex] = child

		return &KVNode[K, V]{
			entryMap: node.entryMap,
			childMap: node.childMap,
			entries:  node.entries,
			children: newChildren,
		}, true
	}

	// Nothing to delete.
	return nil, false
}

// Traverse traverses all key/value pairs and calls the yield() callback on each pair.
// Exits early if yield(key, value) returns false.
func (node *KVNode[K, V]) Traverse(yield func(K, V) bool) bool {
	for _, entry := range node.entries {
		if !yield(entry.key, entry.value) {
			return false
		}
	}

	for _, child := range node.children {
		if !child.Traverse(yield) {
			return false
		}
	}

	return true
}

// TraverseKeys traverses all keys and calls the yield() callback on each key.
// Exits early if yield(key) returns false.
func (node *KVNode[K, V]) TraverseKeys(yield func(K) bool) bool {
	for _, entry := range node.entries {
		if !yield(entry.key) {
			return false
		}
	}

	for _, child := range node.children {
		if !child.TraverseKeys(yield) {
			return false
		}
	}

	return true
}

// TraverseValues traverses all values and calls the yield() callback on each value.
// Exits early if yield(value) returns false.
func (node *KVNode[K, V]) TraverseValues(yield func(V) bool) bool {
	for _, entry := range node.entries {
		if !yield(entry.value) {
			return false
		}
	}

	for _, child := range node.children {
		if !child.TraverseValues(yield) {
			return false
		}
	}

	return true
}
