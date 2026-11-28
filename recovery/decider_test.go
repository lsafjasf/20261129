package recovery

import (
	"testing"
	"time"
)

var t0 = time.Unix(1000, 0)

func newPacket(fec bool) *PacketState {
	return &PacketState{
		Seq:         100,
		DetectedAt:  t0,
		FECCovering: fec,
		FECWaitedAt: t0,
	}
}

func TestFECPreferredWhenCovered(t *testing.T) {
	d := NewDecider(DefaultBudgets())
	dec := d.Decide(newPacket(true), t0.Add(5*time.Millisecond))
	if dec.Action != ActionWaitFEC {
		t.Fatalf("FEC 覆盖时应等待 FEC，得到 %v", dec.Action)
	}
	if dec.EstimatedRecovery <= 0 || dec.EstimatedRecovery > DefaultBudgets().FECWait {
		t.Fatalf("FEC 预计恢复时间应不超过 FECWait，得到 %v", dec.EstimatedRecovery)
	}
}

func TestFECWaitExpiryFallsBackToNACK(t *testing.T) {
	b := DefaultBudgets()
	d := NewDecider(b)
	p := newPacket(true)
	dec := d.Decide(p, t0.Add(b.FECWait+time.Millisecond))
	if dec.Action != ActionNACK {
		t.Fatalf("FEC 等待超时后应转 NACK，得到 %v", dec.Action)
	}
}

func TestNACKRetryLimitEscalatesToKeyframe(t *testing.T) {
	b := DefaultBudgets()
	b.Deadline = 10 * time.Second // 放宽截止预算，单独验证重试次数上限
	d := NewDecider(b)
	p := newPacket(false)
	// 用完全部重试次数。
	for i := 0; i <= b.MaxNACKRetries; i++ {
		at := t0.Add(time.Duration(i) * b.NACKTimeout)
		if dec := d.Decide(p, at); dec.Action != ActionNACK {
			t.Fatalf("第 %d 次应决策为 NACK，得到 %v", i+1, dec.Action)
		}
		d.OnNACKSent(p, at)
	}
	at := t0.Add(time.Duration(b.MaxNACKRetries+1) * b.NACKTimeout)
	if dec := d.Decide(p, at); dec.Action != ActionRequestKeyframe {
		t.Fatalf("重试耗尽后应请求关键帧，得到 %v", dec.Action)
	}
}

func TestInsufficientBudgetSkipsNACK(t *testing.T) {
	b := DefaultBudgets()
	d := NewDecider(b)
	p := newPacket(false)
	// 剩余预算不足一次 NACK 往返。
	at := t0.Add(b.Deadline - b.NACKTimeout + time.Millisecond)
	if dec := d.Decide(p, at); dec.Action != ActionRequestKeyframe {
		t.Fatalf("剩余预算不足一次 RTT 时应直接请求关键帧，得到 %v", dec.Action)
	}
}

func TestKeyframeRateLimitGivesUp(t *testing.T) {
	b := DefaultBudgets()
	d := NewDecider(b)
	d.OnKeyframeRequested(t0)
	p := newPacket(false)
	p.DetectedAt = t0.Add(100 * time.Millisecond)
	at := p.DetectedAt.Add(b.Deadline - b.NACKTimeout + time.Millisecond)
	if dec := d.Decide(p, at); dec.Action != ActionGiveUp {
		t.Fatalf("关键帧限速中应放弃，得到 %v", dec.Action)
	}
}

func TestPastDeadlineRequestsKeyframe(t *testing.T) {
	b := DefaultBudgets()
	d := NewDecider(b)
	p := newPacket(false)
	if dec := d.Decide(p, t0.Add(b.Deadline+time.Millisecond)); dec.Action != ActionRequestKeyframe {
		t.Fatalf("超过截止时间应请求关键帧，得到 %v", dec.Action)
	}
}

func TestNoInfiniteRetransmit(t *testing.T) {
	b := DefaultBudgets()
	d := NewDecider(b)
	p := newPacket(false)
	nacks := 0
	// 模拟长时间未恢复：决策不允许无限发 NACK。
	for now := t0; now.Before(t0.Add(10 * time.Second)); now = now.Add(b.NACKTimeout) {
		dec := d.Decide(p, now)
		if dec.Action == ActionNACK {
			nacks++
			d.OnNACKSent(p, now)
		}
	}
	if nacks > b.MaxNACKRetries+1 {
		t.Fatalf("NACK 次数 %d 超过上限 %d", nacks, b.MaxNACKRetries+1)
	}
}
