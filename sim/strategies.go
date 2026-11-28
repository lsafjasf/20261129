package sim

import (
	"math/rand"
	"time"

	"rtprecovery/recovery"
)

// frameLoss 返回一帧内丢失的包数。
func frameLoss(p Params, lost []bool, frame int) int {
	cnt := 0
	for i := frame * p.PacketsPerFrame; i < (frame+1)*p.PacketsPerFrame && i < len(lost); i++ {
		if lost[i] {
			cnt++
		}
	}
	return cnt
}

// RunNACKOnly 基线策略：只发 NACK，不考虑 FEC，重试耗尽后请求关键帧。
func RunNACKOnly(p Params, b recovery.Budgets) Stats {
	rng := rand.New(rand.NewSource(p.Seed))
	lost := lossPattern(p, p.Frames*p.PacketsPerFrame, rng)
	st := Stats{Name: "NACK-only（现状基线）"}
	for f := 0; f < p.Frames; f++ {
		m := frameLoss(p, lost, f)
		if m == 0 {
			continue
		}
		var lat time.Duration
		ok := false
		for r := 0; r <= b.MaxNACKRetries; r++ {
			st.NACKSent += m
			lat += b.NACKTimeout
			if allRetxSucceed(m, p.RetxLossProb, rng) {
				ok = true
				break
			}
		}
		if !ok {
			st.Keyframes++
			lat += b.RTT + p.KeyframeEncode
		}
		finish(&st, lat, b.Deadline)
	}
	return st
}

// RunFECAware 预算感知策略：由 recovery.Decider 在 FEC / NACK / 关键帧
// 之间决策。使用全局时间轴，关键帧请求全局限速；超过播放截止时间的
// 帧直接丢弃。
func RunFECAware(p Params, b recovery.Budgets) Stats {
	rng := rand.New(rand.NewSource(p.Seed))
	lost := lossPattern(p, p.Frames*p.PacketsPerFrame, rng)
	st := Stats{Name: "FEC 感知 + 预算（本方案）"}
	d := recovery.NewDecider(b)
	base := time.Unix(0, 0)
	frameDur := time.Duration(p.PacketsPerFrame) * p.PacketInterval
	for f := 0; f < p.Frames; f++ {
		m := frameLoss(p, lost, f)
		if m == 0 {
			continue
		}
		firstSeq := f * p.PacketsPerFrame
		detectAt := base.Add(time.Duration(f+1) * frameDur)
		ps := &recovery.PacketState{
			Seq:         uint16(firstSeq),
			DetectedAt:  detectAt,
			FECCovering: fecCovers(p, lost, firstSeq),
			FECWaitedAt: detectAt,
		}
		now := detectAt
		for {
			dec := d.Decide(ps, now)
			switch dec.Action {
			case recovery.ActionWaitFEC:
				now = now.Add(dec.EstimatedRecovery)
				st.FECRecoveries++
				finish(&st, now.Sub(detectAt), b.Deadline)
			case recovery.ActionNACK:
				if ps.NACKCount > 0 && now.Sub(ps.LastNACKAt) < b.NACKTimeout {
					now = ps.LastNACKAt.Add(b.NACKTimeout) // 等在途重传
					continue
				}
				d.OnNACKSent(ps, now)
				st.NACKSent += m
				now = now.Add(b.NACKTimeout)
				if allRetxSucceed(m, p.RetxLossProb, rng) {
					finish(&st, now.Sub(detectAt), b.Deadline)
				} else {
					continue // 重传再丢，回到决策器
				}
			case recovery.ActionRequestKeyframe:
				d.OnKeyframeRequested(now)
				st.Keyframes++
				now = now.Add(b.RTT + p.KeyframeEncode)
				finish(&st, now.Sub(detectAt), b.Deadline)
			default: // ActionGiveUp
				st.DroppedFrames++
			}
			break
		}
	}
	return st
}

// RunKeyframeImmediate 对照策略：一丢包就请求关键帧。
func RunKeyframeImmediate(p Params, b recovery.Budgets) Stats {
	rng := rand.New(rand.NewSource(p.Seed))
	lost := lossPattern(p, p.Frames*p.PacketsPerFrame, rng)
	st := Stats{Name: "立即请求关键帧（对照）"}
	for f := 0; f < p.Frames; f++ {
		if frameLoss(p, lost, f) == 0 {
			continue
		}
		st.Keyframes++
		finish(&st, b.RTT+p.KeyframeEncode, b.Deadline)
	}
	return st
}

func allRetxSucceed(m int, lossProb float64, rng *rand.Rand) bool {
	for i := 0; i < m; i++ {
		if rng.Float64() < lossProb {
			return false
		}
	}
	return true
}

func finish(st *Stats, lat, deadline time.Duration) {
	if lat > deadline {
		st.DroppedFrames++
		return
	}
	st.RecoveredFrames++
	st.Latencies = append(st.Latencies, lat)
}
