package dedup

import "fmt"

// Rules 去重与能量上限的可配置参数。
type Rules struct {
	// AngleToleranceDeg：两方向角距不超过该值即视为"覆盖相同方向"。
	AngleToleranceDeg float64
	// EnergyCap：同一方向簇内、同一时刻允许的最大线性能量总和。
	// 取 1.0 表示任一方向上的渲染能量不得超过单路满幅。
	EnergyCap float64
	// PreferBed：冲突时优先保留 bed；默认 false，优先保留 object
	// （对象携带精确元数据，通常比 bed 声道更具表现力）。
	PreferBed bool
}

// DefaultRules 给出一组保守默认值：
// 5° 方向容差、能量上限 1.0、冲突时保留对象。
var DefaultRules = Rules{
	AngleToleranceDeg: 5.0,
	EnergyCap:         1.0,
	PreferBed:         false,
}

// Action 裁决动作类型。
type Action string

const (
	// ActionDedup 方向+时间均重叠，丢弃一路以消除能量翻倍。
	ActionDedup Action = "dedup"
	// ActionCoexist 方向重叠但时间不重叠，两路都保留。
	ActionCoexist Action = "coexist-time-disjoint"
	// ActionCap 方向簇峰值能量超限，按比例压缩。
	ActionCap Action = "energy-cap"
)

// Decision 一条可审计的裁决记录，必须解释"为什么这么选"。
type Decision struct {
	Action  Action
	Kept    []string // 保留的 Source ID
	Dropped []string // 被丢弃/压缩的 Source ID
	Reason  string   // 人可读的裁决解释
}

// Result 裁决输出：调整后的声源列表 + 全部裁决记录。
type Result struct {
	Sources   []Source
	Decisions []Decision
}

// Resolve 对输入声源依次应用去重规则与能量上限规则。
func Resolve(sources []Source, rules Rules) Result {
	res := Result{}
	kept := dedupPairs(sources, rules, &res)
	res.Sources = capEnergy(kept, rules, &res)
	return res
}

// preferred 返回跨类型冲突两路中应保留的一路。
func (r Rules) preferred(a, b Source) (keep, drop Source) {
	if (a.Kind == KindBed) == r.PreferBed {
		return a, b
	}
	return b, a
}

// dedupPairs 处理对象/bed 两两之间的方向冲突。
func dedupPairs(sources []Source, rules Rules, res *Result) []Source {
	dropped := map[int]bool{}
	for i := 0; i < len(sources); i++ {
		for j := i + 1; j < len(sources); j++ {
			if dropped[i] || dropped[j] {
				continue
			}
			a, b := sources[i], sources[j]
			// 去重只针对 object×bed 的跨类型重复；
			// 同类声源同向叠加是合法混音，交由能量上限处理。
			if a.Kind == b.Kind {
				continue
			}
			dist := a.Dir.AngularDistance(b.Dir)
			if dist > rules.AngleToleranceDeg {
				continue
			}
			if !a.Time.Overlaps(b.Time) {
				res.Decisions = append(res.Decisions, Decision{
					Action: ActionCoexist,
					Kept:   []string{a.ID, b.ID},
					Reason: fmt.Sprintf(
						"%s 与 %s 方向重叠（角距 %.2f° ≤ 容差 %.1f°），"+
							"但时间区间 [%.2f,%.2f) 与 [%.2f,%.2f) 不相交，"+
							"不会同时发声，两路都保留，无需去重。",
						a.ID, b.ID, dist, rules.AngleToleranceDeg,
						a.Time.Start, a.Time.End, b.Time.Start, b.Time.End),
				})
				continue
			}
			keep, drop := rules.preferred(a, b)
			dropIdx := i
			if drop.ID == b.ID {
				dropIdx = j
			}
			dropped[dropIdx] = true
			res.Decisions = append(res.Decisions, Decision{
				Action:  ActionDedup,
				Kept:    []string{keep.ID},
				Dropped: []string{drop.ID},
				Reason: fmt.Sprintf(
					"%s 与 %s 方向重叠（角距 %.2f° ≤ 容差 %.1f°）且时间重叠，"+
						"同向渲染会使中心能量翻倍；保留 %s（%s），丢弃 %s。",
					a.ID, b.ID, dist, rules.AngleToleranceDeg,
					keep.ID, preferReason(keep, rules), drop.ID),
			})
		}
	}
	var kept []Source
	for i, s := range sources {
		if !dropped[i] {
			kept = append(kept, s)
		}
	}
	return kept
}

// preferReason 解释保留 keep 而非 drop 的依据。
func preferReason(keep Source, rules Rules) string {
	if keep.Kind == KindObject {
		return "对象携带精确位置元数据，按规则优先于 bed"
	}
	return "规则配置 PreferBed=true，bed 优先于对象"
}
