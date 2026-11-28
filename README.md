# 20261129

## 时间戳对齐的自由视点深度候选

`temporalalign` 用 Go 实现彩色帧与异步深度帧的局部时间对齐，避免用固定整帧偏移掩盖快速横移时的运动差异。

### 流程

1. 以彩色帧时间戳为目标，在 `MaxTimeDelta` 内保留多个深度帧，并标记 `Before` / 非 `Before`。
2. 将每个深度帧通过自身内参、位姿和目标视点位姿前向重投影。
3. 在目标视点的每个图块内建立多帧几何参考：
   - 两帧可见时取更近的可见深度；
   - 三帧及以上可见时取中值深度。
4. 对每个候选输出：
   - `DepthError`：相对几何参考的中值相对深度误差；
   - `DepthConflict`：超过 `DepthTolerance` 的像素比例；
   - `Occlusion`：几何参考存在但该候选缺失的目标像素比例；
   - `Coverage`、时间差和无量纲综合分（时间项为 `delta / MaxTimeDelta`）。
5. 每个图块分别选择最佳前帧 `BeforeID` 和最佳后帧 `AfterID`，并在 `FramePairs` 统计局部帧对。

### 使用

```go
aligner := temporalalign.NewAligner(temporalalign.AlignerConfig{
    MaxTimeDelta:    50 * time.Millisecond,
    TileWidth:       16,
    TileHeight:      16,
    DepthTolerance:  0.05,
    OcclusionWeight: 2,
    TimeWeight:      0.1,
})

evidence, err := aligner.Align(colorFrame, depthFrames, freeView)
```

读取 `evidence.Tiles[y][x].BeforeID` 和 `AfterID` 即可得到该区域应使用的前后深度帧；`Candidates` 保留所有候选的完整证据，方便渲染端做加权、回退或调试。

### 验证

```sh
go test ./...
```

测试覆盖：

- 时间窗外帧不会被采用；
- 同一目标时间戳下，不同图块可以选择不同前帧；
- 深度超差会记录为 `DepthConflict`；
- 横移位姿会产生实际像素重投影，而不是只比较时间戳。
