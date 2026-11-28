// 命令 rtprecovery 模拟突发丢包场景，对比三种恢复策略的恢复时延。
package main

import (
	"fmt"
	"time"

	"rtprecovery/recovery"
	"rtprecovery/sim"
)

func main() {
	b := recovery.DefaultBudgets()
	p := sim.DefaultParams()

	fmt.Println("=== 恢复路径理论耗时 ===")
	fmt.Printf("FEC 解码    : ~%v（0 RTT，等冗余包到达，上限 FECWait）\n", b.FECWait)
	fmt.Printf("NACK 重传   : ~%v/轮（1 RTT+余量），最多 %d 轮\n",
		b.NACKTimeout, b.MaxNACKRetries+1)
	fmt.Printf("关键帧请求  : ~%v（1 RTT + 编码 %v）\n",
		b.RTT+p.KeyframeEncode, p.KeyframeEncode)
	fmt.Printf("播放截止预算: %v，关键帧限速: %v\n\n", b.Deadline, b.KeyframeMinInterval)

	fmt.Printf("=== 模拟场景：%d 帧 x %d 包，突发丢包 %.0f%% x %d 包，重传再丢率 %.0f%% ===\n",
		p.Frames, p.PacketsPerFrame, p.BurstProb*100, p.BurstLen, p.RetxLossProb*100)

	results := []sim.Stats{
		sim.RunNACKOnly(p, b),
		sim.RunFECAware(p, b),
		sim.RunKeyframeImmediate(p, b),
	}

	fmt.Printf("\n%-26s %8s %8s %8s %8s %6s %6s %6s\n",
		"策略", "平均时延", "P50", "P95", "丢帧", "NACK", "FEC", "关键帧")
	for _, s := range results {
		fmt.Printf("%-26s %8v %8v %8v %8d %6d %6d %6d\n",
			s.Name,
			s.Mean().Round(time.Millisecond),
			s.Percentile(50).Round(time.Millisecond),
			s.Percentile(95).Round(time.Millisecond),
			s.DroppedFrames, s.NACKSent, s.FECRecoveries, s.Keyframes)
	}
}
