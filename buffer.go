package mediabuf

import (
	"errors"
	"sort"
	"time"
)

var (
	// ErrLate 表示对象序号已被先前的提交集合冻结，迟到块被丢弃，
	// 不允许再改变已做出的播放决策。
	ErrLate = errors.New("mediabuf: object is later than the frozen commit watermark")
	// ErrDuplicate 表示相同 ID 的对象已在缓冲中。
	ErrDuplicate = errors.New("mediabuf: duplicate object ID")
	// ErrFull 表示缓冲区达到内存上界，对象被拒绝。
	ErrFull = errors.New("mediabuf: buffer is full")
)

// Stats 记录缓冲区的运行计数。
type Stats struct {
	Received   uint64 // 成功入缓冲的块数
	Committed  uint64 // 通过 Commit/Flush 冻结提交的块数
	Late       uint64 // 因越过冻结水位线被丢弃的迟到块数
	Duplicates uint64 // 重复块数
	Expired    uint64 // 被 Expire 主动丢弃的过期块数
	Rejected   uint64 // 因容量上界被拒绝的块数
}

// Buffer 是面向 WebTransport 媒体流的乱序重排缓冲区。
//
// 语义：
//   - 块可乱序到达，按 (ObjectID, MediaTime) 双重排序后成批提交；
//   - Commit 一到期就冻结当前提交集合，之后任何 ObjectID 不高于
//     水位线的迟到块都会被丢弃，无法再改变播放决策；
//   - 内存有界：块数与字节数均不超过配置上限。
//
// Buffer 不是并发安全的；WebTransport 的接收循环通常是单 goroutine，
// 如需跨 goroutine 使用请自行加锁。
type Buffer struct {
	maxChunks int
	maxBytes  int64

	pending *index

	// watermark 是已冻结的最大对象 ID；hasFrozen 区分初始空水位。
	watermark uint64
	hasFrozen bool

	Stats Stats
}

// New 创建缓冲区。maxChunks 与 maxBytes 为硬上界（<=0 表示该维度不限，
// 但两者同时不限会破坏有界性，调用方应至少设置一个）。
func New(maxChunks int, maxBytes int64) *Buffer {
	return &Buffer{
		maxChunks: maxChunks,
		maxBytes:  maxBytes,
		pending:   newIndex(),
	}
}

// Len 返回当前缓冲的块数。
func (b *Buffer) Len() int { return b.pending.len() }

// Bytes 返回当前缓冲的负载字节数。
func (b *Buffer) Bytes() int64 { return b.pending.nbytes }

// Push 接收一个乱序到达的块。
//
// 迟到块（ObjectID <= 冻结水位线）与重复块被立即丢弃；超出容量上界时
// 返回 ErrFull，缓冲区保持不变，保证内存始终有界。
func (b *Buffer) Push(c Chunk) error {
	if b.hasFrozen && c.ObjectID <= b.watermark {
		b.Stats.Late++
		return ErrLate
	}
	if _, ok := b.pending.get(keyOf(&c)); ok {
		b.Stats.Duplicates++
		return ErrDuplicate
	}
	if b.maxChunks > 0 && b.pending.len() >= b.maxChunks {
		b.Stats.Rejected++
		return ErrFull
	}
	if b.maxBytes > 0 && b.pending.nbytes+int64(len(c.Data)) > b.maxBytes {
		b.Stats.Rejected++
		return ErrFull
	}
	b.pending.add(c)
	b.Stats.Received++
	return nil
}

// Commit 冻结并返回所有 Deadline 不晚于 now 的块，
// 按 (ObjectID, MediaTime) 双重排序。若没有到期块，返回空集合。
//
// 冻结在返回前完成：水位线立即推进到本批最大 ObjectID，之后到达的
// 迟到块只能被丢弃，无法篡改本集合。
func (b *Buffer) Commit(now time.Time) *CommitSet {
	var due []*entry
	for {
		e, ok := b.pending.peekDeadline()
		if !ok || e.chunk.Deadline.After(now) {
			break
		}
		b.pending.remove(e)
		due = append(due, e)
	}
	return b.freeze(due)
}

// Flush 冻结并返回缓冲区中全部剩余对象（例如流结束时）。
func (b *Buffer) Flush() *CommitSet {
	all := make([]*entry, 0, b.pending.len())
	for _, e := range b.pending.byKey {
		all = append(all, e)
	}
	for _, e := range all {
		b.pending.remove(e)
	}
	return b.freeze(all)
}

// Expire 丢弃所有 Deadline 不晚于 now 的对象（消费方放弃等待时使用）。
// 被丢弃对象的 ID 同样推进冻结水位线：播放决策（跳过）已经做出，
// 之后的重传块不得再改变它。
func (b *Buffer) Expire(now time.Time) int {
	n := 0
	for {
		e, ok := b.pending.peekDeadline()
		if !ok || e.chunk.Deadline.After(now) {
			break
		}
		b.pending.remove(e)
		b.advance(e.chunk.ObjectID)
		b.Stats.Expired++
		n++
	}
	return n
}

// freeze 把一批已取出的 entry 排序、冻结为 CommitSet，并推进水位线。
func (b *Buffer) freeze(batch []*entry) *CommitSet {
	chunks := make([]Chunk, len(batch))
	for i, e := range batch {
		chunks[i] = e.chunk
		b.advance(e.chunk.ObjectID)
	}
	sort.Slice(chunks, func(i, j int) bool { return orderLess(&chunks[i], &chunks[j]) })
	b.Stats.Committed += uint64(len(chunks))
	return &CommitSet{chunks: chunks}
}

func (b *Buffer) advance(id uint64) {
	if !b.hasFrozen || id > b.watermark {
		b.watermark = id
		b.hasFrozen = true
	}
}
