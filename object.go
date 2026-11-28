package mediabuf

import "time"

// Chunk 是通过 WebTransport 到达的一个媒体数据块。
// 块可以乱序到达；同一对象（ObjectID 相同）的块共享截止时间，
// 并各自携带用于播放决策的媒体时间。
type Chunk struct {
	// ObjectID 是所属媒体对象在轨道内的单调序号（传输序）。
	ObjectID uint64
	// MediaTime 是该块在媒体时间轴上的呈现时间戳（tick）。
	MediaTime int64
	// Deadline 是所属对象必须被提交（进入播放决策）的最后时刻。
	Deadline time.Time
	// Data 是块负载。
	Data []byte
}

// orderLess 定义提交集合内的双重排序：先按对象序号，再按媒体时间。
func orderLess(a, b *Chunk) bool {
	if a.ObjectID != b.ObjectID {
		return a.ObjectID < b.ObjectID
	}
	return a.MediaTime < b.MediaTime
}

// CommitSet 是一次冻结的提交集合。
//
// 集合在创建时按 (ID, MediaTime) 双重排序并冻结：此后 Buffer 不再持有
// 这些对象，任何迟到的同序号块都会被拒绝，无法改变已经做出的播放决策。
type CommitSet struct {
	chunks []Chunk
}

// Len 返回集合中的对象数。
func (s *CommitSet) Len() int { return len(s.chunks) }

// At 返回第 i 个块（按双重排序序）。
func (s *CommitSet) At(i int) Chunk { return s.chunks[i] }

// Chunks 返回集合内容的副本，调用方可安全修改。
func (s *CommitSet) Chunks() []Chunk {
	out := make([]Chunk, len(s.chunks))
	copy(out, s.chunks)
	return out
}
