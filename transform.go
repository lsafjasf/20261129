package main

// Encoding 描述某个面切片在编码/存储时相对规范朝向的几何变换。
// 解码不依赖人工试方向：采样时把规范 (u,v) 经 Apply 变换到存储坐标即可。
type Encoding struct {
	Rot90 int  // 顺时针 90° 的次数，0..3
	FlipH bool // 水平翻转
	FlipV bool // 垂直翻转（上下颠倒的切片靠它纠正）
}

// Apply 把规范坐标 (u,v)∈[0,1]² 变换到存储坐标。先翻转再旋转，
// 编码与解码共用同一函数，保证互逆一致。
func (e Encoding) Apply(u, v float64) (float64, float64) {
	if e.FlipH {
		u = 1 - u
	}
	if e.FlipV {
		v = 1 - v
	}
	for i := 0; i < e.Rot90%4; i++ {
		u, v = 1-v, u
	}
	return u, v
}

// Identity 判断是否为恒等编码。
func (e Encoding) Identity() bool {
	return e.Rot90%4 == 0 && !e.FlipH && !e.FlipV
}
