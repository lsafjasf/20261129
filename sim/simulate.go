// Package sim 用离散事件模拟对比三种丢包恢复策略的恢复时延。
package sim

import (
	"math/rand"
	"sort"
	"time"
)

// Params 描述模拟场景。
type Params struct {
	Frames          int // 模拟的帧数
	PacketsPerFrame int // 每帧的 RTP 包数
	PacketInterval  time.Duration
	FECGroupSize    int           // 一个 FEC 组包含的媒体包数
	FECRedundancy   int           // 每组冗余包数（可恢复的丢包上限）
	BurstProb       float64       // 每个包触发突发丢包的概率
	BurstLen        int           // 突发丢包长度（连续丢包数）
	RetxLossProb    float64       // 重传包再次丢失的概率
	KeyframeEncode  time.Duration // 编码器产出关键帧的耗时
	Seed            int64
}

// DefaultParams 返回一个典型弱网场景：RTT 60ms 下偶发 2-4 包突发丢失。
func DefaultParams() Params {
	return Params{
		Frames:          3000,
		PacketsPerFrame: 4,
		PacketInterval:  2 * time.Millisecond,
		FECGroupSize:    8,
		FECRedundancy:   2,
		BurstProb:       0.02,
		BurstLen:        3,
		RetxLossProb:    0.1,
		KeyframeEncode:  20 * time.Millisecond,
		Seed:            42,
	}
}

// Stats 是一种策略的模拟结果。
type Stats struct {
	Name            string
	RecoveredFrames int
	DroppedFrames   int
	Latencies       []time.Duration // 每个恢复帧的恢复时延
	NACKSent        int
	Keyframes       int
	FECRecoveries   int
}

// Mean 返回平均恢复时延。
func (s *Stats) Mean() time.Duration {
	if len(s.Latencies) == 0 {
		return 0
	}
	var sum time.Duration
	for _, l := range s.Latencies {
		sum += l
	}
	return sum / time.Duration(len(s.Latencies))
}

// Percentile 返回恢复时延的分位数值（p 取 0-100）。
func (s *Stats) Percentile(p float64) time.Duration {
	if len(s.Latencies) == 0 {
		return 0
	}
	sorted := make([]time.Duration, len(s.Latencies))
	copy(sorted, s.Latencies)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	idx := int(float64(len(sorted)-1) * p / 100)
	return sorted[idx]
}

// lossPattern 预生成整条流的丢包图样（突发模型）。
func lossPattern(p Params, totalPackets int, rng *rand.Rand) []bool {
	lost := make([]bool, totalPackets)
	for i := 0; i < totalPackets; i++ {
		if rng.Float64() < p.BurstProb {
			for j := 0; j < p.BurstLen && i+j < totalPackets; j++ {
				lost[i+j] = true
			}
			i += p.BurstLen - 1
		}
	}
	return lost
}

// fecCovers 判断丢失包所在 FEC 组内丢包数是否不超过冗余度。
func fecCovers(p Params, lost []bool, seq int) bool {
	start := seq / p.FECGroupSize * p.FECGroupSize
	cnt := 0
	for i := start; i < start+p.FECGroupSize && i < len(lost); i++ {
		if lost[i] {
			cnt++
		}
	}
	return cnt <= p.FECRedundancy
}
