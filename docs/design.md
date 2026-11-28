# Blu-ray 无缝分支音频切换分析器

`branchcheck` 分析多个播放列表（MPLS 模型）共享 clip（m2ts 模型）时的
无缝分支切换，定位会造成音频**重复（duplication）**或**截断（truncation）**
的切换点。

## 时间基

- PlayItem `IN/OUT` 使用 MPLS 的 45 kHz 时基（27 MHz / 600）。
- PES `PTS/DTS` 使用 90 kHz 时基，分析前把 45 kHz 统一乘 2 转成 90 kHz。
- 音频帧长（90 kHz tick）= `samplesPerFrame * 90000 / sampleRateHz`。
  例如 AC3 48 kHz、1536 样本/帧 = 2880 ticks = 32 ms。

## 输入模型

见 `internal/model/types.go` 与 `testdata/*.json`：

- `clips[]`：每个 clip 给出视频 PTS 范围和若干音频流；音频流声明编码器
  参数、首帧 PTS、末帧结束 PTS 与 preroll 帧数。
- `playlists[].items[]`：clip 引用 + 45 kHz IN/OUT + 是否 seamless。

真实 BD 目录（`BDMV/PLAYLIST/*.mpls`、`*.clpi`、`*.m2ts`）可由提取器
转换成该 manifest，分析器本身不依赖具体容器解析。

## 检查项与诊断代码

共享与入口
- `shared_segment`（info）：同一 clip 被多个 play item 复用，是后续成对
  比较的索引。
- `entry_outside_video` / `zero_length_item`（error）：入口窗口超出 clip
  媒体范围或长度为零。
- `entry_before_audio_start`（error）：IN 点早于首个可解码音频帧，前导
  样本无法合成。
- `entry_past_audio_end`（error）：IN 点不早于末帧结束 PTS。

Preroll（预滚）
- `preroll_underflow`（error）：入口帧之前需要 `prerollFrames` 个帧来
  初始化解码器，但这些帧在 clip 内缺失，前导音频被截断。进入 clip 首帧
  属于正常的碟片起点 encoder delay（解码器以静音填充），不报此问题。
- `preroll_overlap_duplication`（error / 非 seamless 降为 warning）：两个
  分支进入同一 clip 的位置不同，后一分支的 preroll 解码窗口落入前一分支
  已经呈现过的区间；若切换时把 preroll 帧也呈现，就会重复这段音频。

帧对齐
- `subframe_entry`（warning）：IN 点落在音频帧中间，必须丢弃部分样本，
  否则首帧被截断。
- `frame_boundary_mismatch`（error / 非 seamless 为 warning）：两个分支的
  入口落在不同音频帧（按帧索引比较），切换必然截断一侧并重解码另一侧。
- `subframe_discard_mismatch_{truncation,duplication}`：入口在同一帧但
  子帧残差不同，两个分支丢弃的样本数不一致，分别对应丢样本或重播样本。

播放列表内部时间轴
- `timeline_gap_truncation`（error）：同一 clip 相邻 item 之间出现 PTS
  缺口，缺口音频被丢弃。
- `timeline_overlap_duplication`（error）：相邻 item 的 PTS 区间交叠，
  交叠音频被呈现两次。
- `cross_clip_subframe_entry`（warning）：跨 clip 的 seamless 连接点落在
  帧中间。

## 用法

```sh
go run ./cmd/branchcheck testdata/demo_manifest.json
go run ./cmd/branchcheck --json --severity warning testdata/demo_manifest.json
```

退出码：存在 error 级诊断时为 1，manifest 非法或参数错误为 2，否则 0。
