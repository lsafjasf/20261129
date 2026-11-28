package mediabuf

import "container/heap"

// entry 是缓冲区内部的共享节点：同一个 entry 同时进入
// 对象序堆与截止时间堆，通过两个下标互相定位，删除时双堆同步。
type entry struct {
	chunk   Chunk
	orderIx int // 在 orderHeap 中的下标
	dlIx    int // 在 deadlineHeap 中的下标
}

// orderHeap 按 (ID, MediaTime) 双重排序的最小堆。
type orderHeap []*entry

func (h orderHeap) Len() int { return len(h) }

func (h orderHeap) Less(i, j int) bool { return orderLess(&h[i].chunk, &h[j].chunk) }

func (h orderHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].orderIx = i
	h[j].orderIx = j
}

func (h *orderHeap) Push(x any) {
	e := x.(*entry)
	e.orderIx = len(*h)
	*h = append(*h, e)
}

func (h *orderHeap) Pop() any {
	old := *h
	n := len(old)
	e := old[n-1]
	old[n-1] = nil
	e.orderIx = -1
	*h = old[:n-1]
	return e
}

// deadlineHeap 按 Deadline 排序的最小堆，用于快速找到到期对象。
type deadlineHeap []*entry

func (h deadlineHeap) Len() int { return len(h) }

func (h deadlineHeap) Less(i, j int) bool {
	return h[i].chunk.Deadline.Before(h[j].chunk.Deadline)
}

func (h deadlineHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].dlIx = i
	h[j].dlIx = j
}

func (h *deadlineHeap) Push(x any) {
	e := x.(*entry)
	e.dlIx = len(*h)
	*h = append(*h, e)
}

func (h *deadlineHeap) Pop() any {
	old := *h
	n := len(old)
	e := old[n-1]
	old[n-1] = nil
	e.dlIx = -1
	*h = old[:n-1]
	return e
}

// chunkKey 唯一标识一个块：所属对象 + 媒体时间。
type chunkKey struct {
	objectID uint64
	media    int64
}

func keyOf(c *Chunk) chunkKey { return chunkKey{objectID: c.ObjectID, media: c.MediaTime} }

// index 维护 chunkKey -> entry 以及两个堆，保证插入/删除在两侧一致。
type index struct {
	byKey  map[chunkKey]*entry
	byOrd  orderHeap
	byDl   deadlineHeap
	nbytes int64
}

func newIndex() *index {
	return &index{byKey: make(map[chunkKey]*entry)}
}

func (ix *index) len() int { return len(ix.byKey) }

func (ix *index) get(k chunkKey) (*entry, bool) {
	e, ok := ix.byKey[k]
	return e, ok
}

func (ix *index) add(c Chunk) {
	e := &entry{chunk: c}
	ix.byKey[keyOf(&c)] = e
	heap.Push(&ix.byOrd, e)
	heap.Push(&ix.byDl, e)
	ix.nbytes += int64(len(c.Data))
}

// remove 从两个堆与映射中删除 entry。
func (ix *index) remove(e *entry) {
	delete(ix.byKey, keyOf(&e.chunk))
	heap.Remove(&ix.byOrd, e.orderIx)
	heap.Remove(&ix.byDl, e.dlIx)
	ix.nbytes -= int64(len(e.chunk.Data))
}

// peekDeadline 返回截止时间最早的对象，用于到期检查。
func (ix *index) peekDeadline() (*entry, bool) {
	if len(ix.byDl) == 0 {
		return nil, false
	}
	return ix.byDl[0], true
}
