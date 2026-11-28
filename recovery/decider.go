package recovery

import (
	"fmt"
	"time"
)

// PacketState 跟踪一个丢失 RTP 包的恢复进度。
type PacketState struct {
	Seq         uint16
	DetectedAt  time.Time // 发现丢失的时刻
	NACKCount   int       // 已发送的 NACK 次数
	LastNACKAt  time.Time
	FECCovering bool // 是否被某个 FEC 组覆盖
	FECWaitedAt time.Time
	Resolved    bool
}

// Decider 按预算在 FEC / NACK / 关键帧之间做恢复决策。
// 所有方法都以 now 显式传入时间，便于确定性测试与模拟。
type Decider struct {
	b Budgets

	lastKeyframeAt time.Time
	hasKeyframe    bool
}

func NewDecider(b Budgets) *Decider { return &Decider{b: b} }

// remaining 返回距播放截止的剩余预算。
func (d *Decider) remaining(p *PacketState, now time.Time) time.Duration {
	return p.DetectedAt.Add(d.b.Deadline).Sub(now)
}

// fecEstimate 估计 FEC 恢复的剩余耗时：冗余包已在路上，等待有上限。
func (d *Decider) fecEstimate(p *PacketState, now time.Time) time.Duration {
	deadline := p.FECWaitedAt.Add(d.b.FECWait)
	if !now.Before(deadline) {
		return 0 // 等待窗口已过，调用方应升级
	}
	return deadline.Sub(now)
}

// nackEstimate 估计一次 NACK 重传的恢复耗时（1 个 RTT 量级）。
func (d *Decider) nackEstimate() time.Duration { return d.b.NACKTimeout }

// keyframeEstimate 估计关键帧路径的恢复耗时：
// 1 RTT（请求上行 + 编码器反应 + 数据下行）加关键帧传输开销。
func (d *Decider) keyframeEstimate() time.Duration {
	return d.b.RTT + d.b.RTT/2
}

// Decide 为一个丢失包决定下一步动作。
//
// 决策顺序：
//  1. 有 FEC 覆盖且等待未超时、预计能在截止前完成 -> 等 FEC（0 RTT，最快）。
//  2. FEC 等待超时或预计赶不上 -> 若重试次数与剩余预算都够，发 NACK。
//  3. 重试耗尽或剩余预算不够一次 RTT -> 请求关键帧（受限速约束）。
//  4. 关键帧在限速中 -> 放弃，丢帧。
func (d *Decider) Decide(p *PacketState, now time.Time) Decision {
	if p.Resolved {
		return Decision{Action: ActionGiveUp, Reason: "已恢复"}
	}
	rem := d.remaining(p, now)
	if rem <= 0 {
		return d.keyframeOrGiveUp(now, "超过播放截止时间")
	}

	// 1. FEC 优先：不需要 RTT，是最快的恢复路径。
	if p.FECCovering && p.NACKCount == 0 {
		est := d.fecEstimate(p, now)
		if now.Before(p.FECWaitedAt.Add(d.b.FECWait)) && est <= rem {
			return Decision{
				Action:            ActionWaitFEC,
				EstimatedRecovery: est,
				Reason:            "FEC 组内冗余可覆盖，零 RTT 恢复",
			}
		}
		// FEC 等待窗口已过：冗余包大概率也丢了，立即转 NACK，
		// 不再消耗更多时间等待。
	}

	// 2. NACK：次数和剩余预算都足够时才值得重传。
	if p.NACKCount <= d.b.MaxNACKRetries {
		est := d.nackEstimate()
		if est <= rem {
			// 距上次 NACK 不足一个超时周期则继续等，避免重复洪泛。
			if p.NACKCount > 0 && now.Sub(p.LastNACKAt) < d.b.NACKTimeout {
				return Decision{
					Action:            ActionNACK,
					EstimatedRecovery: est,
					Reason:            "等待上一次 NACK 的重传响应",
				}
			}
			return Decision{
				Action:            ActionNACK,
				EstimatedRecovery: est,
				Reason: fmt.Sprintf("第 %d 次 NACK（上限 %d 次）",
					p.NACKCount+1, d.b.MaxNACKRetries+1),
			}
		}
	}

	// 3. 重传无望：剩余预算连一次 RTT 都不够，或重试已耗尽。
	return d.keyframeOrGiveUp(now, "NACK 预算耗尽，重传已赶不上截止时间")
}

func (d *Decider) keyframeOrGiveUp(now time.Time, reason string) Decision {
	if d.hasKeyframe && now.Sub(d.lastKeyframeAt) < d.b.KeyframeMinInterval {
		return Decision{
			Action: ActionGiveUp,
			Reason: reason + "；关键帧请求限速中，放弃本帧",
		}
	}
	return Decision{
		Action:            ActionRequestKeyframe,
		EstimatedRecovery: d.keyframeEstimate(),
		Reason:            reason + "；请求关键帧重建参考链",
	}
}

// OnNACKSent 记录一次 NACK 发出。
func (d *Decider) OnNACKSent(p *PacketState, now time.Time) {
	p.NACKCount++
	p.LastNACKAt = now
}

// OnKeyframeRequested 记录一次关键帧请求发出（用于限速）。
func (d *Decider) OnKeyframeRequested(now time.Time) {
	d.lastKeyframeAt = now
	d.hasKeyframe = true
}
