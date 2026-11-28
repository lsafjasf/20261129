# 20261129

DASH 多 Period 时间线与确定性切换（Go）。

解决的问题：多个 Period 在同一 presentation time 上重叠，客户端切换后
音频轨重新起播。根因通常是把 Period@id 当作唯一身份、用字符串比较决定
切换，以及缺少 presentation / period / media 三套时钟的精确映射。

## 三套时钟

所有时间用精确有理数 `dash.Rat`（`num/timescale`）表示，决策路径不使用
浮点数，并对负数做向下取整，保证不同 timescale（如 48 kHz 音频与 90 kHz
视频）下结果完全一致。

映射恒等式（ISO/IEC 23009-1）：

```
t_presentation = periodStart + (t_media - presentationTimeOffset)
```

- `PresentationToPeriod` / `PeriodToPresentation`：统一时间线与 Period 内相对时间互转。
- `PresentationToMedia` / `MediaToPresentation`：叠加或扣除 AdaptationSet 的
  `presentationTimeOffset`，在该 AdaptationSet 自己的 timescale 上给出媒体时间。
- 边界处首个样本的媒体时间等于 PTO，映射回的 presentation time 是 Period 边界
  本身，因此音频在共享时钟上继续而不是从 0 重新起播。

## 重叠、缺口与重复 ID

`dash.Normalize` 按固定规则归一并输出 `Timeline`：

- 排序键固定：`Start` 升序，其次文档 `Order`，再其次 `ID` 字典序；清单顺序
  只用于平局裁决，不能重排不同起点。
- 时长缺失时由后继 Period 起点推断；最后一个开放 Period 显式报错，禁止猜测。
- 重叠策略可配置（默认 `OverlapPreferNewer`）：
  - PreferNewer：裁剪较早 Period，记录 `Trimmed` 与 `EarlyTerminated`；
  - PreferOlder：保留较早 Period，将较晚 Period 顺延到其结束点；
  - 被完全包含的 Period 标记 `Contained`，不拥有任何 presentation time。
- 缺口输出为 `Gap`，切换时以 discontinuity 跳过，绝不伪造时间戳填充。
- Period@id 不保证唯一：重复 id 通过 `DuplicateIDError` 上报，但时间线仍然
  构建，并为每个 Period 分配独立且不复用的 `UID`。身份判断不依赖 id 字符串。

## 确定性切换序列

`SwitchPlanner.Plan` 只依赖新旧两条时间线与配置，输出有序 `Plan`/`Step`，
不依赖 map 迭代、id 字符串或墙钟。

身份匹配（`MatchIdentities`）条件：

1. AdaptationSet 指纹一致（codec / init / SegmentTemplate / Representation）；
2. 时间区间相接或重叠；
3. 两侧时间线都没有缺口隔开该边界。

指纹相同则复用解码器管线（不重新加载 init、不重启音频），否则执行完整
reinit。固定步骤顺序为：

```
FlushGap(若有) -> MatchIdentity -> FinishOld -> DrainDecoder ->
HoldClock -> ReusePipeline | ReinitPipeline -> PrimeDecoder -> PresentFirst
```

`HoldClock` 保持共享 presentation clock，新 Period 首帧携带绝对时间戳；
`DrainDecoder` 先播完旧 Period 缓冲到边界样本，是消除可闻重启的关键。

## 运行

```
go test ./...
go run ./cmd/dashdemo
```

演示覆盖重叠裁剪、缺口、重复 id、PTO 映射往返，以及复用与 reinit 两条切换路径。
