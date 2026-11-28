// Package dedup 实现 ADM 对象（object）与离散 bed 在渲染前的
// 去重与能量上限规则。
//
// 背景问题：当一个 ADM 对象与一个离散 bed 覆盖相同方向时，
// 渲染器会把两路信号都投向同一声像位置，导致该方向中心能量翻倍。
// 本包提供：
//  1. 去重规则：方向重叠且时间重叠时，只保留一路；
//  2. 能量上限：同一方向簇内同时发声的能量总和不得超过上限；
//  3. 位置重叠但时间不重叠的事件：不去重，两路都保留；
//  4. 每一次冲突裁决都必须附带可审计的解释。
package dedup

import (
	"fmt"
	"math"
)

// Kind 标识信号来源类型。
type Kind int

const (
	KindObject Kind = iota // ADM 对象（携带元数据的单点声源）
	KindBed                // 离散 bed（固定声道布局）
)

func (k Kind) String() string {
	if k == KindBed {
		return "bed"
	}
	return "object"
}

// Direction 球面方向，单位为度。
// Az 为方位角（0=正前，顺时针为正），El 为仰角。
type Direction struct {
	Az float64
	El float64
}

// AngularDistance 返回两方向的大圆角距（度）。
func (d Direction) AngularDistance(o Direction) float64 {
	az1, el1 := d.Az*math.Pi/180, d.El*math.Pi/180
	az2, el2 := o.Az*math.Pi/180, o.El*math.Pi/180
	cos := math.Sin(el1)*math.Sin(el2) +
		math.Cos(el1)*math.Cos(el2)*math.Cos(az1-az2)
	cos = math.Max(-1, math.Min(1, cos))
	return math.Acos(cos) * 180 / math.Pi
}

// TimeRange 半开区间 [Start, End)，单位秒。
type TimeRange struct {
	Start float64
	End   float64
}

// Overlaps 判断两个时间区间是否存在正长度的交集。
func (t TimeRange) Overlaps(o TimeRange) bool {
	return t.Start < o.End && o.Start < t.End
}

// Source 一路待渲染的声源（对象或 bed）。
type Source struct {
	ID     string
	Kind   Kind
	Dir    Direction
	Time   TimeRange
	Energy float64 // 线性能量（非 dB）
}

func (s Source) String() string {
	return fmt.Sprintf("%s[%s] az=%.1f el=%.1f t=[%.2f,%.2f) E=%.3f",
		s.Kind, s.ID, s.Dir.Az, s.Dir.El, s.Time.Start, s.Time.End, s.Energy)
}
