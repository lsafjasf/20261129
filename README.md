# PTS-anchored trick-play timeline

这个包只用 Go 标准库，根据各清晰度档位的 I 帧 PTS 建立点播拖动时间表。
它不按“GOP 序号 × 标称 GOP 长度”推算时间，因此非均匀 GOP、B 帧 DTS/PTS
差异以及长视频拖动都不会累积成分钟级漂移。

## 工作方式

- 每个 `Keyframe.PTS` 先转换为主时间线偏移：`PTS - Timeline.Origin`。
- 同一位置的多个清晰度 I 帧合并为一个 `Entry`，每个清晰度保留为 `Variant`。
- `Entry.EndTime` 来自下一个 I 帧的实际 PTS 差；最后一帧使用视频总时长。
- 拖动目标由 `锚点 + 墙钟位移 × 倍率` 一次算出，不做逐帧累加。
- 缩略图时间标签使用 `Thumbnail.MainTime`，即该 I 帧真实的主时间线位置。

## 用法

```go
origin := 10 * time.Second
timeline, err := trickplay.Build([]trickplay.Rendition{
	{
		ID: "1080p", Width: 1920, Height: 1080,
		Keyframes: []trickplay.Keyframe{
			{PTS: 10 * time.Second, DTS: 10 * time.Second},
			{PTS: 12 * time.Second, DTS: 12 * time.Second},
			{PTS: 15 * time.Second, DTS: 15 * time.Second},
			{PTS: 12*time.Minute + 10*time.Second, DTS: 12*time.Minute + 10*time.Second},
		},
	},
	{
		ID: "720p", Width: 1280, Height: 720,
		Keyframes: []trickplay.Keyframe{
			{PTS: 10 * time.Second, DTS: 10 * time.Second},
			{PTS: 12 * time.Second, DTS: 12 * time.Second},
			{PTS: 15 * time.Second, DTS: 15 * time.Second},
			{PTS: 12*time.Minute + 10*time.Second, DTS: 12*time.Minute + 10*time.Second},
		},
	},
}, trickplay.BuildOptions{
	Origin:   &origin,
	Duration: 30 * time.Minute,
})
if err != nil {
	log.Fatal(err)
}

scrubber, err := trickplay.NewScrubber(timeline, 8, 10*time.Minute)
if err != nil {
	log.Fatal(err)
}
scrubber.SetPreferredResolution(trickplay.Resolution{Width: 1280, Height: 720})

// 8x 拖动 15 秒，对应主时间线 10:00 + 2:00 = 12:00。
thumbnail, ok := scrubber.SeekWall(15 * time.Second)
if ok {
	render(thumbnail.RenditionID, thumbnail.MainTime)
}
```

`Schedule` 可一次生成整段 trick-play 表。`Interval` 是墙钟间隔；
设置 250ms、倍率 8 时，会每 2 秒主时间线取一个 I 帧：

```go
frames, err := timeline.Schedule(trickplay.ScheduleOptions{
	Rate:     8,
	Interval: 250 * time.Millisecond,
})
```

每个 `TrickPlayFrame` 都同时包含 `Target`（由倍率换算出的主时间线目标）
和 `Thumbnail.MainTime`（实际选中 I 帧的真实时间）。目标与 I 帧之间只保留
一个 GOP 内的量化误差，不会随播放时长增长。

## 输入注意事项

- `PTS` 与 `DTS` 应使用同一时间基转换到 `time.Duration`。
- 如果同一 GOP 在不同档位的 IDR PTS 存在几毫秒编码偏差，可设置
  `BuildOptions.MergeWindow` 合并这些位置。
- `Original PTS` 不从零开始时，用 `BuildOptions.Origin` 指定主时间线零点；
  不指定则使用所有档位中最早的 I 帧 PTS。
