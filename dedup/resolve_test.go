package dedup

import (
	"strings"
	"testing"
)

func obj(id string, az, el, start, end, energy float64) Source {
	return Source{ID: id, Kind: KindObject,
		Dir: Direction{az, el}, Time: TimeRange{start, end}, Energy: energy}
}

func bed(id string, az, el, start, end, energy float64) Source {
	return Source{ID: id, Kind: KindBed,
		Dir: Direction{az, el}, Time: TimeRange{start, end}, Energy: energy}
}

func findDecision(res Result, a Action) *Decision {
	for i := range res.Decisions {
		if res.Decisions[i].Action == a {
			return &res.Decisions[i]
		}
	}
	return nil
}

func hasSource(res Result, id string) bool {
	for _, s := range res.Sources {
		if s.ID == id {
			return true
		}
	}
	return false
}

// 对象与 bed 同向且时间重叠：必须去重，默认保留对象，且给出解释。
func TestDedupObjectBeatsBed(t *testing.T) {
	res := Resolve([]Source{
		obj("obj1", 0, 0, 0, 10, 0.8),
		bed("bed1", 1, 0, 2, 8, 0.8),
	}, DefaultRules)

	if len(res.Sources) != 1 || !hasSource(res, "obj1") {
		t.Fatalf("应只保留 obj1，实际: %v", res.Sources)
	}
	d := findDecision(res, ActionDedup)
	if d == nil {
		t.Fatal("缺少 dedup 裁决记录")
	}
	if d.Reason == "" || !strings.Contains(d.Reason, "能量翻倍") {
		t.Fatalf("裁决必须解释冲突原因，实际: %q", d.Reason)
	}
	t.Logf("解释: %s", d.Reason)
}

// 位置重叠但时间不重叠：两路都保留，并记录共存说明。
func TestTimeDisjointEventsCoexist(t *testing.T) {
	res := Resolve([]Source{
		obj("obj1", 0, 0, 0, 5, 0.6),
		bed("bed1", 0, 0, 5, 10, 0.6),
	}, DefaultRules)

	if len(res.Sources) != 2 {
		t.Fatalf("时间不重叠应保留两路，实际: %v", res.Sources)
	}
	d := findDecision(res, ActionCoexist)
	if d == nil || !strings.Contains(d.Reason, "不相交") {
		t.Fatalf("缺少时间不相交的共存解释: %+v", res.Decisions)
	}
	t.Logf("解释: %s", d.Reason)
}

// 边界：End == Start 的相邻区间不算重叠（半开区间）。
func TestTouchingIntervalsNotOverlapping(t *testing.T) {
	a := TimeRange{0, 5}
	b := TimeRange{5, 10}
	if a.Overlaps(b) {
		t.Fatal("半开区间 [0,5) 与 [5,10) 不应判定为重叠")
	}
}

// 能量上限：同向多路同时发声且总量超限，按比例压缩并解释。
func TestEnergyCapScalesCluster(t *testing.T) {
	res := Resolve([]Source{
		obj("obj1", 0, 0, 0, 10, 0.7),
		obj("obj2", 2, 0, 1, 9, 0.7),
		obj("obj3", 90, 0, 0, 10, 0.9), // 方向远离，不受影响
	}, DefaultRules)

	var s1, s2, s3 Source
	for _, s := range res.Sources {
		switch s.ID {
		case "obj1":
			s1 = s
		case "obj2":
			s2 = s
		case "obj3":
			s3 = s
		}
	}
	if got := s1.Energy + s2.Energy; got > DefaultRules.EnergyCap+1e-9 {
		t.Fatalf("簇能量 %.3f 超过上限 %.3f", got, DefaultRules.EnergyCap)
	}
	if s3.Energy != 0.9 {
		t.Fatalf("远方向声源不应被压缩，实际 %.3f", s3.Energy)
	}
	d := findDecision(res, ActionCap)
	if d == nil || !strings.Contains(d.Reason, "压缩系数") {
		t.Fatalf("缺少能量上限解释: %+v", res.Decisions)
	}
	t.Logf("解释: %s", d.Reason)
}

// PreferBed=true 时冲突保留 bed。
func TestPreferBed(t *testing.T) {
	rules := DefaultRules
	rules.PreferBed = true
	res := Resolve([]Source{
		obj("obj1", 0, 0, 0, 10, 0.5),
		bed("bed1", 0, 0, 0, 10, 0.5),
	}, rules)
	if len(res.Sources) != 1 || !hasSource(res, "bed1") {
		t.Fatalf("PreferBed 应保留 bed1，实际: %v", res.Sources)
	}
}

// 方向相距超过容差：互不干扰，不产生任何裁决。
func TestDistantDirectionsUntouched(t *testing.T) {
	res := Resolve([]Source{
		obj("obj1", 0, 0, 0, 10, 0.9),
		bed("bed1", 45, 0, 0, 10, 0.9),
	}, DefaultRules)
	if len(res.Sources) != 2 || len(res.Decisions) != 0 {
		t.Fatalf("远方向不应触发规则，实际: %+v", res)
	}
}
