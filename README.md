# Hysteretic audio jitter buffer

一个只依赖 Go 标准库的播放缓冲控制器。它解决的核心问题是：网络抖动时
目标缓冲深度不要在阈值附近来回扩缩，同时网络恢复后实际队列也不能长期保留
高延迟。

控制器不直接播放音频，也不做 WSOLA/resampling。它按包到达事件输入网络观测量，
输出：

- 新的目标缓冲深度（整帧变化）；
- 实际深队列需要丢弃的整帧样本数；
- 与丢弃配套的交叉淡化样本数，用于避免拼接爆音。

## 输入信号

每次 `Observe` 输入一个包的序号、到达时间、媒体时间戳、播放截止时间和当前
可播放队列深度。控制器维护三个滑动窗口：

1. 包间隔偏差

   `d_i = |(arrival_i - arrival_{i-1}) - (media_i - media_{i-1}) / sampleRate|`

   取最近 `JitterWindow` 内的 p95。媒体时间差包含了中间丢包造成的间隔，
   所以不会把“连续丢三包后到达”误判成零 jitter。

2. 丢包率

   包序号缺口计为 lost，正常新包计为 received，
   `lossRate = lost / (lost + received)`，窗口为 `LossWindow`。

3. 播放截止时间

   `headroom = deadline - arrival`。`headroom < 0` 为迟到；小于
   `DeadlineGuard` 为紧急。截止时间窗口同时统计迟到的包数。

## 目标深度

稳态需求只由基线和 jitter 构成：

```text
steadyNeed = baseline + frameRoundUp(1.5 * jitterP95)
```

临时压力只在网络不稳定时加在稳态需求上：

```text
stressNeed = steadyNeed + lossBoost + deadlineBoost
```

`lossBoost` 和 `deadlineBoost` 都有上限，不会因为一次持续丢包把目标缓冲永久
抬高到最大值。

## 迟滞规则

- 扩张：`stressNeed >= target + UpBand` 持续 `UpConfirm`，或当前包已触及
  播放截止时间；每次最多增加 `MaxUpStep`，且受 `UpCooldown` 限制。
- 收缩：必须连续健康（无丢包、无迟到、无截止时间压力）至少 `HealthyFor`，
  并且 `steadyNeed <= target - DownBand`；每次只减 `MaxDownStep`，且受
  `DownCooldown` 限制。
- 扩张使用 `stressNeed`，收缩只使用 `steadyNeed`。因此丢包/迟到产生的临时
  抬升不会成为永久延迟。
- 双向冷却和较长的健康窗口构成时间迟滞；`UpBand`/`DownBand` 构成深度迟滞。
  默认两者都是一帧，但扩张确认 40 ms、健康窗口 600 ms、收缩冷却 250 ms，
  时间上的不对称才是主要防抖手段。

## 恢复后的延迟回落

目标深度回落还不够：固定采样率播放时，实际队列不会自动缩短。控制器因此
额外处理实际队列：

```text
if healthy && buffered > target + DrainBand:
    after DrainHold, at most once per DrainCooldown:
        shed = frameRoundDown(buffered - target), capped by MaxDrainStep
```

默认最多每 200 ms 丢一帧（20 ms），即约 10% 的追赶速度。这样不会无限保留
高延迟，也不会像连续变速那样对每个样本做周期性拉伸。丢弃只发生在健康的
帧边界；丢包/迟到期间即使队列很深也不裁剪。

## 样本连续性

- 所有目标变化和 `ShedSamples` 都是 `FrameSamples` 的整数倍。
- 扩张只调整下一帧的播放时间，不改变采样率；不要为追赶目标在每个样本上
  做变速。
- 收缩请求 `ShedSamples` 时，调用方在帧边界移除该段音频，并用
  `CrossfadeSamples`（默认 5 ms）做等功率交叉淡化。
- 真正的欠载由解码器/PLC 只补齐缺失区间；控制器不会为了“填满目标”主动
  合成整段音频。

这会把连续拉伸换成偶发的帧级拼接。对于实时语音，这通常比持续抖动导致的
周期性变速更可控，也更容易验证样本连续性。

## 使用

```go
c := jitterbuf.New(48000, 960) // 48 kHz, 20 ms frames

d := c.Observe(jitterbuf.Observation{
    Seq:               seq,
    Arrival:           arrival,
    MediaStartSamples: mediaStart,
    Deadline:          deadline,
    BufferedSamples:   queuedAfterEnqueue,
})

applyTargetAtFrameBoundary(d.TargetSamples)
if d.ShedSamples > 0 {
    shedFramesAtBoundary(d.ShedSamples, d.CrossfadeSamples)
}
```

`Decision` 还输出 `JitterP95Samples`、`LossRate`、`DeadlineMisses`、
`Healthy` 和 `Reason`，可直接用于日志、指标和测试。

## 验证

```bash
go test ./...
```

测试覆盖：

- 周期性 ±10 ms 抖动下目标只扩张一次，不发生周期性反复扩缩；
- 连续丢包和迟到会抬升目标；
- 吞吐恢复后目标和实际深队列均回落到基线附近；
- 所有目标变化、丢弃量和冷却间隔都满足帧对齐约束。
