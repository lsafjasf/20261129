# dvbepg

小型 Go 库，用来合并 DVB EIT 中的节目事件。EIT 会重复广播同一个事件，
同一节目也可能跨越午夜；如果直接把每次收到的记录追加到节目单，时长就会
被重复累计。本实现按稳定事件身份合并，不以标题或开始时间作为去重键。

## 合并规则

- 稳定身份是 `(service, event_id)`。`service` 包含
  `original_network_id`、`transport_stream_id` 和 `service_id`，避免不同
  复用同一 event ID 的频道互相覆盖。
- `version` 是 EIT 的五位 `version_number`。同版本重复记录只补全缺失字段；
  新版本替换旧版本；旧版本重传不会覆盖新数据。版本从 31 回绕到 0 也按
  序号方向处理。
- 同版本重复事件不会把 `duration` 相加。结束时间始终为
  `start + duration`，跨午夜、跨月或跨年都保持为一条绝对时间区间。
- 同标题的不同 event ID 是不同节目，不会被合并。
- 取消事件会保留为墓碑。之后如果收到旧版本重传，不会让已取消节目重新出现；
  更高版本若明确恢复节目，则可以重新出现。
- `ApplySnapshot` 可处理“新版本 EIT 中事件消失”的取消语义。快照版本更旧时
  整个快照会被忽略；比快照版本更新的事件也不会被旧快照误取消。

## Go API

```go
events := []dvbepg.Event{
    {
        Service:  service,
        EventID:  100,
        Version:  7,
        Start:    start,
        Duration: 90 * time.Minute,
        Title:    "Late Movie",
    },
    // EIT 重复广播的同一条记录。
    duplicate,
}

epg := dvbepg.Merge(events)
fmt.Println(epg[0].Duration) // 90m，而不是 3h
fmt.Println(epg[0].End())    // 次日 01:00
```

需要持续接收更新时使用有状态的 `Merger`：

```go
merger := dvbepg.NewMerger()
merger.Apply(event)

// 一个完整的 service/version 快照；缺失的事件会被取消。
merger.ApplySnapshot(dvbepg.Snapshot{
    Service: service,
    Version: version,
    Events:  currentEvents,
})

for _, event := range merger.Events() {
    fmt.Println(event.EventID, event.Start, event.Duration)
}
```

EIT 的 MJD 与 BCD 字段可以直接解析：

```go
start, err := dvbepg.ParseDVBStartTime(startTimeField) // 5 bytes
duration, err := dvbepg.ParseDVBDuration(durationField) // 3 bytes
```

`ParseDVBStartTime` 返回 UTC 时间。展示层可以在最后一步转换到本地时区；
合并和时长计算不依赖本地日期边界。

## CLI

输入可以是事件数组，也可以是带 `service`、`version` 和 `events` 的快照对象：

```sh
go run ./cmd/dvbepg -input events.json
```

默认只输出未取消事件；`-all` 同时输出取消墓碑。`duration` 使用 Go
`time.Duration` 的纳秒整数表示，`start` 使用 RFC 3339。

## 测试

```sh
go test ./...
```
