# 耳机专用可调 Crossfeed（Go 标准库）

解决两个相反的监听问题：

- 耳机左右声道完全隔离，侧向声像“头中定位”、不自然；
- 简单按扬声器方式混合又会削弱幻像中心，让对白变虚。

本实现只对耳机监听生效，把信号分解为 Mid（相干/直达，含中心对白）与
Side（侧向/环境），并用两条物理意义明确的通路分别处理，最后由立体声联动
look-ahead 限制器保证峰值安全。仅依赖 Go 标准库。

## 信号结构

- 直达声通路（作用于 `Side`）：耳间延迟 `DirectDelaySec` 加头部阴影低通
  `DirectCutoffHz`，干湿信号按 `cos/sin` 能量守恒旋转混合。
- 早期侧反射通路（仅 `Side`）：更暗的低通 `ReflectionCutoffHz`、Schroeder
  全通去相关、更长的到达延迟 `ReflectionDelaySec`，再以反相加回两声道。
- `Mid` 全程直通，因此 `L_out + R_out == L_in + R_in` 逐样本严格成立；
  中心内容（`Side=0`）在任何反射量下都完全不变，对白不会变虚。
- 限制器对两声道施加同一个增益（stereo-linked），只整体缩放单声道和，
  不改变其形状；ceiling 设为 `1.0` 时完全旁路、零增益影响。

## 安全保证（均有测试覆盖）

- 单声道总和：crossfeed 级误差为浮点机器精度（demo 实测约 2.2e-16）。
- 峰值安全：瞬时攻击的 look-ahead brickwall，输出不超过 `Ceiling`。
- 中心对白：反射量从 0 调到 0.9，相干中心信号偏差为 0。
- 扬声器模式：`MonitorSpeaker` 原样直通，不做任何处理。

## 用法

```go
cfg := crossfeed.PresetSpeakerLike(48000) // 或 PresetMild / PresetOff / DefaultConfig
cfg.Amount = 0.3            // 直达 crossfeed 强度 [0,1]
cfg.ReflectionAmount = 0.25 // 早期侧反射强度 [0,1]，不影响中心
cfg.Ceiling = 0.95          // 约 -0.45 dBFS
proc, _ := crossfeed.New(cfg)
proc.Process(left, right)   // 非交错，原地处理
// 或 proc.ProcessInterleaved(interleavedFrame)
```

运行演示（生成 `artifacts/dry.wav` 与 `artifacts/crossfeed.wav` 并打印统计）：

```sh
go run ./cmd/crossfeed-demo artifacts
go test ./...
```

## 文件

- `crossfeed/crossfeed.go`：配置、预设与参数校验。
- `crossfeed/processor.go`：M/S 分解、两条通路与处理器主流程。
- `crossfeed/dsp.go`：一阶低通、Schroeder 全通、环形延迟。
- `crossfeed/limiter.go`：立体声联动 look-ahead 峰值限制器。
- `crossfeed/wav.go`：16-bit PCM WAV 写出。
- `cmd/crossfeed-demo`：可运行演示与安全校验。
