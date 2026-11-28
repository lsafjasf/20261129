// admdedup 演示：ADM 对象与离散 bed 覆盖相同方向时，
// 渲染前如何通过去重与能量上限规则避免中心能量翻倍。
package main

import (
	"fmt"

	"admrender/dedup"
)

func main() {
	sources := []dedup.Source{
		// 场景 1：对象与 bed 同向、同时 —— 原始 bug，中心能量翻倍。
		{ID: "dialog-obj", Kind: dedup.KindObject,
			Dir: dedup.Direction{Az: 0, El: 0}, Time: dedup.TimeRange{Start: 0, End: 4}, Energy: 0.8},
		{ID: "center-bed", Kind: dedup.KindBed,
			Dir: dedup.Direction{Az: 0, El: 0}, Time: dedup.TimeRange{Start: 0, End: 4}, Energy: 0.8},
		// 场景 2：位置重叠但时间不重叠 —— 不应去重。
		{ID: "foley-obj", Kind: dedup.KindObject,
			Dir: dedup.Direction{Az: 30, El: 0}, Time: dedup.TimeRange{Start: 0, End: 2}, Energy: 0.6},
		{ID: "music-bed", Kind: dedup.KindBed,
			Dir: dedup.Direction{Az: 30, El: 0}, Time: dedup.TimeRange{Start: 2, End: 6}, Energy: 0.6},
		// 场景 3：两个对象同向同时，总能量超限 —— 触发能量上限。
		{ID: "obj-a", Kind: dedup.KindObject,
			Dir: dedup.Direction{Az: -60, El: 10}, Time: dedup.TimeRange{Start: 1, End: 5}, Energy: 0.7},
		{ID: "obj-b", Kind: dedup.KindObject,
			Dir: dedup.Direction{Az: -58, El: 10}, Time: dedup.TimeRange{Start: 1, End: 5}, Energy: 0.7},
	}

	res := dedup.Resolve(sources, dedup.DefaultRules)

	fmt.Println("== 裁决记录 ==")
	for _, d := range res.Decisions {
		fmt.Printf("[%s] %s\n", d.Action, d.Reason)
	}
	fmt.Println("\n== 渲染输出 ==")
	for _, s := range res.Sources {
		fmt.Println(s)
	}
}
