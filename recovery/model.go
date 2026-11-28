// Package recovery 实现实时视频 RTP 丢包恢复的决策模型。
//
// 三种恢复路径的典型耗时（从发现丢失到媒体可解码）：
//
//	FEC 解码    : 0 个 RTT。冗余包随媒体流同向到达，等待时间约为组内剩余包
//	              的到达间隔（通常小于一个帧周期）。前提是同组丢包数 <= 冗余度。
//	NACK 重传   : 至少 1 个 RTT。NACK 上行 + 重传下行，若重传包再次丢失还需
//	              第二个 RTT。每次重试都要付出一个 RTT 量级的等待。
//	关键帧请求  : 至少 1 个 RTT + 编码器响应时间 + 关键帧传输时间。关键帧体积
//	              大（常为普通帧 5-10 倍），弱网下传输排队明显，且会清空
//	              整个 GOP 的参考链，是最后的兜底手段。
//
// 因此恢复速度排序通常为：FEC < NACK(一次成功) < NACK(多次重试) < 关键帧。
// 决策器的目标：能用 FEC 就不发 NACK，能在预算内重传就不请求关键帧。
package recovery

import "time"

// Budgets 是恢复预算。核心约束：重传次数有限，等待时间有限，
// 二者共同受 Deadline（播放截止时间）约束，不允许无限重传加无限等待。
type Budgets struct {
	// RTT 是估计的往返时间。
	RTT time.Duration
	// MaxNACKRetries 是单个包允许的最大 NACK 重试次数（不含首次）。
	// 典型值 2-3。超过后不再重传，升级到关键帧请求。
	MaxNACKRetries int
	// NACKTimeout 是发出一次 NACK 后等待重传包的最长时间，
	// 一般取 RTT 加余量（发送端处理 + 网络抖动）。
	NACKTimeout time.Duration
	// FECWait 是等待 FEC 冗余包的最长时间。FEC 包与同组媒体包
	// 几乎同时发出，等待超过该值说明冗余包也丢了，应立即转 NACK。
	FECWait time.Duration
	// Deadline 是帧的播放截止时间（自丢包发现时刻起）。任何恢复
	// 路径预计耗时超过剩余预算时，直接跳过该路径。典型值取抖动
	// 缓冲区深度，如 100-200ms。
	Deadline time.Duration
	// KeyframeMinInterval 是关键帧请求的最小间隔（PLI/FIR 限速），
	// 防止丢包风暴期间反复请求关键帧打爆上行与编码器。
	KeyframeMinInterval time.Duration
}

// DefaultBudgets 返回一组典型的低延迟视频会议预算。
func DefaultBudgets() Budgets {
	return Budgets{
		RTT:                 60 * time.Millisecond,
		MaxNACKRetries:      2,
		NACKTimeout:         90 * time.Millisecond, // RTT + 30ms 余量
		FECWait:             15 * time.Millisecond, // 约一个包组间隔
		Deadline:            150 * time.Millisecond,
		KeyframeMinInterval: 500 * time.Millisecond,
	}
}

// Action 是决策器输出的恢复动作。
type Action int

const (
	// ActionWaitFEC 等待 FEC 冗余包到达后本地解码恢复。
	ActionWaitFEC Action = iota
	// ActionNACK 发送（或重发）NACK 请求重传。
	ActionNACK
	// ActionRequestKeyframe 发送 PLI/FIR 请求关键帧，放弃当前 GOP。
	ActionRequestKeyframe
	// ActionGiveUp 放弃恢复（预算耗尽且关键帧在限速中），丢帧。
	ActionGiveUp
)

func (a Action) String() string {
	switch a {
	case ActionWaitFEC:
		return "WaitFEC"
	case ActionNACK:
		return "NACK"
	case ActionRequestKeyframe:
		return "RequestKeyframe"
	default:
		return "GiveUp"
	}
}

// Decision 是一次恢复决策及其预计恢复时间。
type Decision struct {
	Action Action
	// EstimatedRecovery 是该动作预计的恢复耗时（相对当前时刻）。
	EstimatedRecovery time.Duration
	Reason            string
}
