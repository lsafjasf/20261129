# SMPTE ST 2022-7 双路 RTP 去重（Go 标准库）

纯 Go 标准库实现的 2022-7 hitless merge：两路冗余 RTP 同时到达时按
`(SSRC, RTP sequence number)` 去重，并区分合法互补与内容冲突。

## 包结构

- `rtp` — RFC 3550 报文解析（固定头、CSRC、扩展、padding 剥离）与
  内容比较 `rtp.EqualContent`。
- `redundancy` — 有界双路合并缓冲 `redundancy.Buffer`。

## 合并语义

每个 `(SSRC, seq)` 位置每路最多保留一个包：

| 情况 | 分类 | 行为 |
| --- | --- | --- |
| 两路都到且 RTP 内容完全一致 | `OutcomeHit` | 输出一份，记 hit |
| 只有一路到达 | `OutcomeComplement` | 输出该路包，记 complement |
| 两路都到但内容不同（含时间戳相同、payload 不同） | `OutcomeConflict` | 两份都通过 `Outcome.Packet` / `Outcome.Alt` 上报，不静默选边 |
| 位置已释放后才到达的重复包 | 丢弃 | 记 `LateDuplicates` |
| 同一路对同一 seq 重传 | 保留首份 | 记 `LateDuplicates` |

内容比较覆盖 payload、timestamp、marker、PT、CSRC、扩展头与 padding 标志；
padding 字节本身在解析时剥离，不参与内容判定。

## 有界性保证

- 每个 SSRC 一个固定容量环形缓冲 `PerSSRCWindow`，占用位置永不超过该值。
- 并发 SSRC 数量受 `MaxSSRCs` 限制，超限时淘汰队首 SSRC，其在途包仍然
  作为 outcome 输出而不是静默丢弃。
- 包的释放路径只有三条：超时窗口、环形窗口滚动淘汰、`Flush`/SSRC 淘汰。
- 输出在锁外发送，慢消费者只反压生产者，不会让临界区无限扩大。

## 超时窗口

`Config.Timeout > 0` 时启动后台 sweeper（周期默认 `Timeout/4`），到期位置
即使另一路副本永远缺失也会作为 complement 释放。`Timeout == 0` 时不启动
goroutine，仅靠窗口淘汰与 `Flush` 释放，适合在自己的 goroutine 中驱动的
场景。`Config.Now` 可注入时钟便于测试。

## 序列号与线程安全

- 序列号按 RFC 3550 的模 2^16 前向语义处理，支持 0xffff -> 0x0000 回绕。
- `Insert` / `InsertPacket` / `Flush` / `Stats` / `Close` 均可并发调用，
	竞态检测见 `go test -race ./...`。
- 缓冲不深拷贝报文，outcome 持有的切片别名输入 datagram；底层复用读取
	缓冲区前需自行拷贝。

## 快速使用

```go
b, outcomes := redundancy.NewBuffer(redundancy.Config{
    PerSSRCWindow: 32,
    MaxSSRCs:      8,
    Timeout:       5 * time.Millisecond,
})
defer b.Close()

go func() {
    _ = b.Insert(redundancy.PathA, datagramA)
    _ = b.Insert(redundancy.PathB, datagramB)
}()

for o := range outcomes {
    if o.Class == redundancy.OutcomeConflict {
        // 上报告警：o.Packet 与 o.Alt 内容不一致
    }
    forward(o.Packet.Raw)
}
```

## 测试

```sh
go test ./...
go test -race ./...
```
