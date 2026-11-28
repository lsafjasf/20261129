# 20261129 — Cubemap 球面采样重建

六个面切片可带任意编码朝向（90° 旋转 × 水平/垂直翻转），渲染时按
**相机方向 → 面编号 → 规范 (u,v) → 元数据解码 → 存储坐标** 的解析链采样，
不依赖任何人工调向。

## 结构

- `cube.go` — `FaceDir`/`DirFace` 互逆的面↔方向映射（唯一事实来源）
- `transform.go` — `Encoding{Rot90, FlipH, FlipV}` 元数据与坐标变换
- `image.go` — 图像、双线性采样、切片重编码、PPM 输出
- `render.go` — 针孔相机（yaw/pitch/FOV）与透视渲染
- `main.go` — 构造解析世界，六面各用不同编码切片，渲染 8 个视角到 `out/`

## 运行

```sh
go run .        # 渲染 out/*.ppm
go test -v ./... # 解析验证：互逆性、48 种编码还原、采样误差、接缝连续性
```
