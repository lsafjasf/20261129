# Live emsg media-time scheduler

解析直播 MP4 分片中的 `emsg`，并按媒体 presentation time 触发字幕、广告等
定时事件，而不是按分片接收时间触发。

## 解析

`Parse` 会扫描分片内的 `emsg`，并可递归进入 `moof` / `traf` 等容器。它不会
扫描 `mdat` 负载，因此不会把压缩数据里的偶然字节误认成事件。

- Version 1：直接读取 64 位绝对 `presentation_time`。
- Version 0：读取 `presentation_time_delta`，必须通过
  `WithSegmentStart` 提供该分片最早的 media presentation time。
- 保留 `scheme_id_uri`（`Event.Scheme`）、`value`、`timescale`、
  `presentation_time`、`duration`、`id` 与事件负载。
- 所有比较都使用整数 media ticks；不同 timescale 之间用 128 位乘法精确比较。

```go
segmentStart := emsg.NewMediaTime(sidxEarliestPresentationTime, timescale)
events, err := emsg.Parse(segment, emsg.WithSegmentStart(segmentStart))
if err != nil {
    return err
}
```

如果分片没有 `emsg`，`Parse` 返回空切片和 `nil`。版本 0 未提供分片起点时，
`PresentationTime` 只等于 on-wire 的 delta，适合只需检查字段、尚未挂接媒体
时间线的场景。

## 触发

`Scheduler` 与接收时间完全解耦：

1. 分片到达时调用 `Add` / `AddAll`，只入队，不立即触发。
2. 播放器的媒体时钟前进到某个 presentation time 时调用 `Advance(now)`。
3. 到期事件以 `ActionStart` 发出；有 duration 的区间在
   `presentation_time + duration` 以 `ActionEnd` 发出。

```go
scheduler := emsg.NewScheduler()
scheduler.AddAll(events)

for _, signal := range scheduler.Advance(playbackPresentationTime) {
    switch signal.Action {
    case emsg.ActionStart:
        startEvent(signal.Event)
        if signal.Late {
            metrics.Inc("event.late")
        }
    case emsg.ActionEnd:
        stopEvent(signal.Event)
    }
}
```

`Signal.ScheduledAt` 是事件真正应触发的媒体时间，`Signal.At` 是本次
`Advance` 的时钟值，`Late` 表示客户端发现该事件时已经迟到。

## 重复与持续区间

- 非零 `id` 在同一 scheme 内唯一，重复分片、重分片或时间戳被重新编码时，
  同一逻辑事件只接受一次。
- `id=0` 时按 scheme、value、规范化 presentation time / duration 和负载去重。
- 区间结束由首次入队时计算出的 `start+duration` 决定，不依赖后续分片再次
  携带该事件。
- 迟到事件最多补发一次 start 和一次 end；之后相同事件即使再出现在分片中，
  也不会重新触发。
- `Advance` 的媒体时钟单调递增。`Reset` 会清空去重状态，只应在用户主动
  seek/重播时调用。

## 验证

```sh
go test ./...
go test -race ./...
```
