# sceneaudio

用于“干燥室内 → 大型混响空间”场景切换的 Go 参数规划器。它把房间响应
长度（RT60）转换为预延迟、直达声/湿声淡化区间和对象位置轨迹，并对切换
边界做能量扫描。

## 运行

```bash
go test ./...
go run ./cmd/scenecheck
go run ./cmd/scenecheck -json -direction dry-to-hall
```

示例输出：

```text
dry-studio -> large-hall
  response length : 2.8s
  pre-delay       : 70ms
  direct fade     : 0s .. 700ms (700ms)
  target wet fade : 70ms .. 770ms
  position ramp   : 0s .. 700ms
  object position : {X:0 Y:0 Z:1.5} -> {X:4 Y:-1 Z:8}
  path delay delta: 12.374819ms
  energy boundary : OK (peak ratio 0.942, step 0.0030 <= 0.0150)
```

## 规划规则

设目标房间 RT60 为 `R`，首次早期反射延迟为 `E`，原始预延迟为 `P`。

- `preDelay = clamp(max(P, 0.025R), 8ms, 100ms)`，长混响房间不会继续
  使用干燥房间的短预延迟。
- `fadeDuration = clamp(max(0.25 * max(Rsource, Rtarget),
  2.5 * (preDelay + E), 2 * pathDelayDelta), 180ms, 2s)`。
- 直达声在 `[0, fadeDuration]` 内做 smootherstep 交叉淡化，两条增益之和
  恒为 1。这避免相关直达声在等功率交叉淡化中点产生约 +3 dB 的能量尖峰。
- 目标湿声淡化从 `preDelay` 开始，源湿声淡化从源预延迟开始。早期反射
  因而在所属房间的直达声时间基准内进入，不会在淡化开始时抢跑。
- 对象位置通过独立的 `positionRamp` 在同一直达声窗口内使用 smootherstep
  连续插值；源/目标房间的直达路径时差也计入窗口长度，避免对象位置变化
  导致瞬时延迟跳变。

`PathDelayDelta` 是源场景与目标场景各自“对象到听者”距离对应的传播时差。
它只影响淡化时长，不直接改写房间声学参数。

## 能量验证

`TransitionPlan.ValidateEnergy()` 以 1 ms 步长扫描完整响应窗口。模型使用
连续宽带激励下的直达声、三次早期反射和指数衰减尾音，检查：

- 过渡期间峰值能量不超过源/目标稳态能量上限加容差；
- 所有直达声、源湿声、目标湿声淡化起止点的帧间能量变化不超过限制。

测试同时覆盖“干 → 混响”和“混响 → 干”。`TestEnergyValidatorRejectsAbruptCrossfade`
会把淡化压到 1 ms，确认验证器能拒绝会产生边界突变的计划。

## API

```go
plan, err := sceneaudio.PlanTransition(from, to, sceneaudio.DefaultTransitionConfig())
if err != nil {
    // handle invalid room response
}

srcDirect := plan.SourceDirectGainAt(t)
dstDirect := plan.TargetDirectGainAt(t)
srcWet := plan.SourceWetGainAt(t)
dstWet := plan.TargetWetGainAt(t)
position := plan.PositionAt(t)

report := plan.ValidateEnergy()
if !report.Pass {
    // report.Failures contains peak/step violations
}
```

`RoomResponse.ResponseLength` 和 `EarlyReflectionDelay` 必须使用实际房间
响应测量值；`SourcePosition`/`ListenerPosition` 使用同一世界坐标单位。
