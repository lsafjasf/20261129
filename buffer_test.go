package mediabuf

import (
	"errors"
	"testing"
	"time"
)

var t0 = time.Unix(1_700_000_000, 0)

func at(sec int) time.Time { return t0.Add(time.Duration(sec) * time.Second) }

func chunk(id uint64, mt int64, deadlineSec int, payload int) Chunk {
	return Chunk{
		ObjectID:  id,
		MediaTime: mt,
		Deadline:  at(deadlineSec),
		Data:      make([]byte, payload),
	}
}

func assertOrder(t *testing.T, s *CommitSet, want [][2]int64) {
	t.Helper()
	if s.Len() != len(want) {
		t.Fatalf("commit set len = %d, want %d", s.Len(), len(want))
	}
	for i, w := range want {
		got := s.At(i)
		if got.ObjectID != uint64(w[0]) || got.MediaTime != w[1] {
			t.Fatalf("position %d = (obj %d, mt %d), want (%d, %d)",
				i, got.ObjectID, got.MediaTime, w[0], w[1])
		}
	}
}

// 乱序到达的块在提交时必须按 (ObjectID, MediaTime) 双重排序，
// 同一对象内的块按媒体时间排序。
func TestCommitDualSortsOutOfOrderChunks(t *testing.T) {
	b := New(64, 1<<20)
	// 对象 2 的块先到，且块内媒体时间乱序；对象 1 的块后到。
	for _, c := range []Chunk{
		chunk(2, 200, 10, 8),
		chunk(2, 100, 10, 8),
		chunk(1, 150, 10, 8),
		chunk(2, 300, 10, 8),
		chunk(1, 100, 10, 8),
	} {
		if err := b.Push(c); err != nil {
			t.Fatalf("Push: %v", err)
		}
	}
	// 截止时间未到：不提交任何东西。
	if s := b.Commit(at(9)); s.Len() != 0 {
		t.Fatalf("early commit returned %d chunks", s.Len())
	}
	s := b.Commit(at(10))
	assertOrder(t, s, [][2]int64{{1, 100}, {1, 150}, {2, 100}, {2, 200}, {2, 300}})
	if b.Len() != 0 || b.Bytes() != 0 {
		t.Fatalf("buffer not drained: len=%d bytes=%d", b.Len(), b.Bytes())
	}
}

// 提交集合冻结后，任何迟到块（ObjectID <= 水位线）都必须被拒绝，
// 且不能改变已冻结的集合。
func TestFreezeRejectsLateChunks(t *testing.T) {
	b := New(64, 1<<20)
	mustPush(t, b, chunk(3, 30, 5, 8))
	mustPush(t, b, chunk(5, 50, 5, 8))

	frozen := b.Commit(at(5))
	assertOrder(t, frozen, [][2]int64{{3, 30}, {5, 50}})

	// 对象 3 的迟到重传块：拒绝。
	if err := b.Push(chunk(3, 40, 5, 8)); !errors.Is(err, ErrLate) {
		t.Fatalf("late chunk err = %v, want ErrLate", err)
	}
	// 从未到达过的对象 4（低于水位线 5）：同样拒绝。
	if err := b.Push(chunk(4, 40, 6, 8)); !errors.Is(err, ErrLate) {
		t.Fatalf("gap chunk err = %v, want ErrLate", err)
	}
	// 冻结集合内容不受迟到块影响。
	assertOrder(t, frozen, [][2]int64{{3, 30}, {5, 50}})
	// 高于水位线的新对象仍然接受。
	mustPush(t, b, chunk(6, 60, 8, 8))
	if b.Stats.Late != 2 {
		t.Fatalf("Stats.Late = %d, want 2", b.Stats.Late)
	}
}

// 内存必须有界：块数与字节数达到上界后拒绝新块，且缓冲状态不变。
func TestBoundedMemory(t *testing.T) {
	b := New(2, 16)
	mustPush(t, b, chunk(1, 10, 5, 8))
	mustPush(t, b, chunk(2, 20, 5, 8))

	// 块数上界。
	if err := b.Push(chunk(3, 30, 5, 1)); !errors.Is(err, ErrFull) {
		t.Fatalf("count overflow err = %v, want ErrFull", err)
	}
	// 字节数上界（单独验证：放宽块数）。
	b2 := New(100, 16)
	mustPush(t, b2, chunk(1, 10, 5, 8))
	mustPush(t, b2, chunk(2, 20, 5, 8))
	if err := b2.Push(chunk(3, 30, 5, 1)); !errors.Is(err, ErrFull) {
		t.Fatalf("byte overflow err = %v, want ErrFull", err)
	}
	if b2.Len() != 2 || b2.Bytes() != 16 {
		t.Fatalf("buffer mutated on ErrFull: len=%d bytes=%d", b2.Len(), b2.Bytes())
	}
	if b2.Stats.Rejected != 1 {
		t.Fatalf("Stats.Rejected = %d, want 1", b2.Stats.Rejected)
	}
}

// 重复块（同 ObjectID 同 MediaTime）被丢弃。
func TestDuplicateRejected(t *testing.T) {
	b := New(64, 1<<20)
	mustPush(t, b, chunk(1, 10, 5, 8))
	if err := b.Push(chunk(1, 10, 5, 8)); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("dup err = %v, want ErrDuplicate", err)
	}
	// 同对象不同媒体时间是新块，不是重复。
	mustPush(t, b, chunk(1, 20, 5, 8))
}

// Expire 主动放弃过期对象后，其重传块同样不得改变播放决策。
func TestExpireAdvancesWatermark(t *testing.T) {
	b := New(64, 1<<20)
	mustPush(t, b, chunk(7, 70, 5, 8))
	mustPush(t, b, chunk(9, 90, 5, 8))
	if n := b.Expire(at(5)); n != 2 {
		t.Fatalf("Expire = %d, want 2", n)
	}
	if err := b.Push(chunk(7, 71, 6, 8)); !errors.Is(err, ErrLate) {
		t.Fatalf("retransmit err = %v, want ErrLate", err)
	}
	if b.Stats.Expired != 2 {
		t.Fatalf("Stats.Expired = %d, want 2", b.Stats.Expired)
	}
}

// Flush 冻结并排序全部剩余块（流结束场景）。
func TestFlushCommitsEverythingSorted(t *testing.T) {
	b := New(64, 1<<20)
	mustPush(t, b, chunk(2, 200, 100, 8))
	mustPush(t, b, chunk(1, 100, 100, 8))
	s := b.Flush()
	assertOrder(t, s, [][2]int64{{1, 100}, {2, 200}})
	if b.Len() != 0 {
		t.Fatalf("buffer not empty after Flush")
	}
}

func mustPush(t *testing.T, b *Buffer, c Chunk) {
	t.Helper()
	if err := b.Push(c); err != nil {
		t.Fatalf("Push(obj %d, mt %d): %v", c.ObjectID, c.MediaTime, err)
	}
}
