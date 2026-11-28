# 20261129

Repository initialized for 20261129.

## mediabuf：WebTransport 媒体乱序重排缓冲（纯 Go 标准库）

面向 WebTransport 到达的媒体流：数据块可乱序，每个对象带截止时间。

- **双重排序**：提交集合按 `(ObjectID, MediaTime)` 排序——先对象序号，
  同一对象内按媒体时间；内部用对象序堆 + 截止时间堆双索引维护。
- **冻结语义**：`Commit(now)` 到期即冻结当前提交集合，水位线推进到
  本批最大 `ObjectID`；此后任何迟到块（`ErrLate`）都被丢弃，
  无法改变已做出的播放决策。`Expire` 主动放弃过期对象时同样推进水位线。
- **有界内存**：`New(maxChunks, maxBytes)` 双维度硬上界，超限返回
  `ErrFull` 且缓冲状态不变。

```go
b := mediabuf.New(1024, 4<<20)
_ = b.Push(mediabuf.Chunk{ObjectID: 7, MediaTime: 9000, Deadline: dl, Data: data})
set := b.Commit(time.Now()) // 冻结到期块，按 (ObjectID, MediaTime) 排序
for i := 0; i < set.Len(); i++ {
	play(set.At(i))
}
```

运行测试：`go test ./...`
