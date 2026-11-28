# SCTE-35 HLS 广告边界规划器

针对直播 HLS 清单插入 SCTE-35 后广告起点偏移一个分片的问题，本工具解析
`splice_info_section` 与媒体清单，计算 cue 的绝对时间，并只在实际分片边界执行
切入和恢复。

## 时间模型

- SCTE-35 的 MPEG 时钟为 90 kHz。
- cue 时间按 33 位回绕计算：
  `adjusted_pts = (splice_time.pts_time + pts_adjustment) mod 2^33`。
- `duration` 优先取 `splice_insert.break_duration`，否则取
  `segmentation_descriptor.segmentation_duration`。
- 清单分片时间由 `EXTINF` 从 0 秒开始累计。cue 标签绑定到它后面第一个分片，
  该分片起点是 cue 生效位置的下界。
- 广告起点取 `segment.start >= adjusted_cue_time` 的第一个分片。等于边界时使用
  当前分片，不会再加一个 segment。
- 节目恢复优先使用显式 `EXT-X-CUE-IN`；否则使用
  `adjusted_cue_time + duration`，再按相同规则对齐到分片起点。

## 去重

去重时同时使用所有可用标识：

1. `splice_insert.splice_event_id`
2. `segmentation_descriptor.segmentation_event_id`
3. 无 ID 时使用 cue 时间和 duration 的指纹

任一标识相同即视为重复，在整份清单中只允许产生一组 `ad-start` /
`program-resume` 动作。重复
`CUE-OUT` 会记录到 `duplicates`，不会再次切入。

## 运行

```bash
go run ./cmd/scte35plan -format text examples/live-with-duplicate-cue.m3u8
```

示例输出：

```text
segments=7 playlist_duration=42.000s ad_breaks=1
event=42 cue=12.000s ad_start=12.000s segment=2 resume=24.000s segment=4 duration=12.000s pts_adjustment=540000 start_correction=0.000s resume_correction=0.000s
duplicate_ignored event=42 first_segment=2 repeat_segment=3
warning: ignored duplicate cue event 42 at segment 3
```

默认输出 JSON，包含以下字段：

- `segments`：每个分片的 `start` / `end`
- `ad_breaks`：`pts_adjustment`、`splice_pts`、`adjusted_pts`、`duration`
- `ad_breaks[].ad_start` 与 `ad_start_segment`：广告插入时刻和分片
- `ad_breaks[].program_resume` 与 `resume_segment`：节目恢复时刻和分片
- `start_correction` / `resume_correction`：cue 时间到分片边界的修正量
- `duplicates`：被抑制的重复 cue

```bash
go run ./cmd/scte35plan examples/live-with-duplicate-cue.m3u8
```

也支持从标准输入读取：

```bash
cat live.m3u8 | go run ./cmd/scte35plan -playlist -
```

## 测试

```bash
go test ./...
go vet ./...
```

测试覆盖二进制 cue 解析、33 位 PTS 回绕、`pts_adjustment`、duration 回退、
精确分片边界、显式 `CUE-IN`、恢复边界对齐以及重复 event ID 去重。

## 包结构

- `scte35/`：SCTE-35 `splice_info_section`、命令和 descriptor 解析
- `hls/`：`EXTINF` 累计时间与 cue 标签绑定
- `planner/`：边界对齐、恢复时间计算和广告 ID 去重
- `cmd/scte35plan/`：JSON / 文本 CLI

注意：HLS 的分片时间只存在于媒体清单，主清单中的 variant URI 不参与累计。
解析器会忽略这些 variant URI；输入应包含 `EXTINF` 分片。
