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
	if depth == maxDepth {
		// Max depth, must linear search to handle full hash collisions.
		// Iterate all entries and find matching key if there is any.
		for _, entry := range node.entries {
			if entry.key == key {
				return entry.value, true
			}
		}

		var zero V
		return zero, false
	}

	bitmapPos := getBitmapPos(hash, depth)

	// Check for entry.
	if node.entryMap&bitmapPos != 0 {
		// Get index of entry.
		index := getIndex(node.entryMap, bitmapPos)

		// Check if key matches to ensure no hash collision.
		if entry := node.entries[index]; entry.key == key {
			return entry.value, true
		}

		// Key did not match (hash collision).
		var zero V
		return zero, false
	}

	// Check for child.
	if node.childMap&bitmapPos != 0 {
		// Get index of child.
		index := getIndex(node.childMap, bitmapPos)
		// Recurse on child.
		return node.children[index].get(key, hash, depth+1)
	}

	// Key did not match (no entry or children).
	var zero V
	return zero, false
}

// Insert associates the value with the key.
// Returns the new node that replaces this node after insertion, and bool that is true if
// the key is new (key did not already exist in the CHAMP).
func (node *KVNode[K, V]) Insert(key K, value V, hashSeed maphash.Seed) (KVNode[K, V], bool) {
	h := seedHasher[K]{seed: hashSeed}
	return insertNode(node, key, value, h.hash(key), h, 0)
}

func insertNode[K cmp.Ordered, V any, H keyHasher[K]](
	node *KVNode[K, V],
	key K,
	value V,
	hash uint64,
	hasher H,
	depth int,
) (KVNode[K, V], bool) {
	if depth == maxDepth {
		// Max depth, do not use hashing here to avoid hash collision.
		// Check for existing entry to overwrite.
		for i := range node.entries {
			if node.entries[i].key == key {
				result := KVNode[K, V]{
					entryMap: node.entryMap,
					childMap: node.childMap,
					children: node.children,
					entries:  make([]kvEntry[K, V], len(node.entries)),
				}
				copy(result.entries, node.entries)
				result.entries[i].value = value
				return result, false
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

		result := KVNode[K, V]{
			entryMap: node.entryMap,
			childMap: node.childMap,
			children: node.children,
			entries:  make([]kvEntry[K, V], len(node.entries)+1),
		}
		copy(result.entries[:entryIndex], node.entries[:entryIndex])
		result.entries[entryIndex] = kvEntry[K, V]{key: key, value: value}
		copy(result.entries[entryIndex+1:], node.entries[entryIndex:])

		return result, true
	}

	bitmapPos := getBitmapPos(hash, depth)

	// Check for entry.
	if node.entryMap&bitmapPos != 0 {
		// Entry exists.
		// Get index of entry.
		entryIndex := getIndex(node.entryMap, bitmapPos)

		// Check if key matches to decide whether to overwrite or handle
		// hash collision and propagate to child.
		existingEntry := node.entries[entryIndex]
		if existingEntry.key == key {
			// Overwrite entry (not a collision).
			result := KVNode[K, V]{
				entryMap: node.entryMap,
				childMap: node.childMap,
				children: node.children,
				entries:  make([]kvEntry[K, V], len(node.entries)),
			}
			copy(result.entries, node.entries)
			result.entries[entryIndex].value = value
			return result, false
		}

		// Split existing entry into a child branch.
		child := KVNode[K, V]{}
		child, _ = insertNode(&child, existingEntry.key, existingEntry.value, hasher.hash(existingEntry.key), hasher, depth+1)
		child, _ = insertNode(&child, key, value, hash, hasher, depth+1)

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
		newChildren[childIndex] = &child

		return KVNode[K, V]{
			entryMap: node.entryMap & ^bitmapPos,
			childMap: newChildMap,
			entries:  newEntries,
			children: newChildren,
		}, true
	}

	// Check for child.
	if node.childMap&bitmapPos != 0 {
		// Child exists.
		childIndex := getIndex(node.childMap, bitmapPos)
		child, isNewKey := insertNode(node.children[childIndex], key, value, hash, hasher, depth+1)

		// Mutating an existing child path: structural sharing for entries,
		// and we only allocate a new children slice of the exact same size to update the pointer.
		result := KVNode[K, V]{
			entryMap: node.entryMap,
			childMap: node.childMap,
			entries:  node.entries,
			children: make([]*KVNode[K, V], len(node.children)),
		}
		copy(result.children, node.children)
		result.children[childIndex] = &child

		return result, isNewKey
	}

	// Slot is completely empty: entries length increases by 1, children is shared.
	entryIndex := getIndex(node.entryMap, bitmapPos)
	newEntryMap := node.entryMap | bitmapPos

	result := KVNode[K, V]{
		entryMap: newEntryMap,
		childMap: node.childMap,
		entries:  make([]kvEntry[K, V], len(node.entries)+1),
		children: node.children,
	}
	copy(result.entries[:entryIndex], node.entries[:entryIndex])
	result.entries[entryIndex] = kvEntry[K, V]{key: key, value: value}
	copy(result.entries[entryIndex+1:], node.entries[entryIndex:])

	return result, true
}

// Delete deletes the key and its associated value from the map.
// Returns the new node that replaces this node after deletion, and bool that is true if
// anything was actually deleted.
func (node *KVNode[K, V]) Delete(key K, hashSeed maphash.Seed) (KVNode[K, V], bool) {
	return node.delete(key, maphash.Comparable(hashSeed, key), 0)
}

func (node *KVNode[K, V]) delete(key K, hash uint64, depth int) (KVNode[K, V], bool) {
	if depth == maxDepth {
		for i := range node.entries {
			if node.entries[i].key == key {
				var newEntries []kvEntry[K, V]
				if len(node.entries) > 1 {
					newEntries = make([]kvEntry[K, V], len(node.entries)-1)
					copy(newEntries[:i], node.entries[:i])
					copy(newEntries[i:], node.entries[i+1:])
				}

				return KVNode[K, V]{
					entryMap: node.entryMap,
					childMap: node.childMap,
					entries:  newEntries,
					children: node.children,
				}, true
			}
		}

		return KVNode[K, V]{}, false
	}

	bitmapPos := getBitmapPos(hash, depth)

	if node.entryMap&bitmapPos != 0 {
		entryIndex := getIndex(node.entryMap, bitmapPos)
		if node.entries[entryIndex].key != key {
			return KVNode[K, V]{}, false // Hash collision but different key: item doesn't exist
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

		child, deleted := node.children[childIndex].delete(key, hash, depth+1)
		if !deleted {
			return KVNode[K, V]{}, false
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

			return KVNode[K, V]{
				entryMap: newEntryMap,
				childMap: node.childMap & ^bitmapPos,
				entries:  newEntries,
				children: newChildren,
			}, true
		}

		// Standard child update: structural sharing for entries slice,
		// allocate an exact matching slice size only for the updated child pointer slice.
		newChildren := make([]*KVNode[K, V], len(node.children))
		copy(newChildren, node.children)
		newChildren[childIndex] = &child

		return KVNode[K, V]{
			entryMap: node.entryMap,
			childMap: node.childMap,
			entries:  node.entries,
			children: newChildren,
		}, true
	}

	// Nothing to delete.
	return KVNode[K, V]{}, false
}

// Traverse traverses all key/value pairs and calls the yield() callback on each pair.
// Exits early if yield(key, value) returns false.
func (node *KVNode[K, V]) Traverse(yield func(K, V) bool) bool {
	// If we are at a terminal collision node, ignore bitmaps and yield linearly.
	if node.entryMap == 0 && node.childMap == 0 && len(node.entries) > 0 {
		for _, entry := range node.entries {
			if !yield(entry.key, entry.value) {
				return false
			}
		}
		return true
	}

	var entryIdx, childIdx int

	for i := range 32 {
		bit := uint32(1) << i
		if node.entryMap&bit != 0 {
			if !yield(node.entries[entryIdx].key, node.entries[entryIdx].value) {
				return false
			}
			entryIdx++
		}

		if node.childMap&bit != 0 {
			if !node.children[childIdx].Traverse(yield) {
				return false
			}
			childIdx++
		}
	}

	return true
}

// TraverseKeys traverses all keys and calls the yield() callback on each key.
// Exits early if yield(key) returns false.
func (node *KVNode[K, V]) TraverseKeys(yield func(K) bool) bool {
	// If we are at a terminal collision node, ignore bitmaps and yield linearly.
	if node.entryMap == 0 && node.childMap == 0 && len(node.entries) > 0 {
		for _, entry := range node.entries {
			if !yield(entry.key) {
				return false
			}
		}
		return true
	}

	var entryIdx, childIdx int

	for i := range 32 {
		bit := uint32(1) << i
		if node.entryMap&bit != 0 {
			if !yield(node.entries[entryIdx].key) {
				return false
			}
			entryIdx++
		}

		if node.childMap&bit != 0 {
			if !node.children[childIdx].TraverseKeys(yield) {
				return false
			}
			childIdx++
		}
	}

	return true
}

// TraverseValues traverses all values and calls the yield() callback on each value.
// Exits early if yield(value) returns false.
func (node *KVNode[K, V]) TraverseValues(yield func(V) bool) bool {
	// If we are at a terminal collision node, ignore bitmaps and yield linearly.
	if node.entryMap == 0 && node.childMap == 0 && len(node.entries) > 0 {
		for _, entry := range node.entries {
			if !yield(entry.value) {
				return false
			}
		}
		return true
	}

	var entryIdx, childIdx int

	for i := range 32 {
		bit := uint32(1) << i
		if node.entryMap&bit != 0 {
			if !yield(node.entries[entryIdx].value) {
				return false
			}
			entryIdx++
		}

		if node.childMap&bit != 0 {
			if !node.children[childIdx].TraverseValues(yield) {
				return false
			}
			childIdx++
		}
	}

	return true
}
