# quicmedia — QUIC 媒体对象重放

QUIC stream 是有序字节流，但一条媒体 stream 上会依次承载很多对象。
记录中的 `StreamOffset` 只对 `(StreamID, ObjectSeq)` 这个组合有意义：
不同对象的 offset 即使相同、交叉或跳跃，也不能被拼进同一个媒体对象。

本包按 stream 与 object 双重边界重组分片，不要求：

- 不同对象之间的 stream offset 连续；
- 对象按 `ObjectSeq` 顺序完成；
- 分片按到达顺序排列；
- 一个对象完成后，后面的对象才可以重放。

## 使用

```go
r := quicmedia.New()

for _, f := range records {
	objects, err := r.Push(f)
	if err != nil {
		return err
	}
	for _, obj := range objects {
		if obj.Complete {
			play(obj.StreamID, obj.ObjectSeq, obj.Data)
		}
	}
}

// 收到 QUIC FIN 时封口；有缺口的对象会带回 Missing。
for _, obj := range r.CloseAll() {
	if obj.Complete {
		play(obj.StreamID, obj.ObjectSeq, obj.Data)
	} else {
		log.Printf("object (%d,%d) incomplete: %v",
			obj.StreamID, obj.ObjectSeq, obj.Missing)
	}
}
```

记录模型：

```go
type Fragment struct {
	StreamID     uint64
	ObjectSeq    uint64
	StreamOffset uint64
	Data         []byte
	First        bool // 本对象从 StreamOffset 开始
	Final        bool // 对象末片，末端为 StreamOffset+len(Data)
	StreamFin    bool // 该记录同时携带 QUIC stream FIN
}
```

## 完成与关闭

- `Push` 只返回本次真正完成的对象。对象内部必须从已知起点到 `Final`
  终点连续覆盖；缺任何一段都不会交付。
- `Final` 可以先于前面的分片到达。若对象起点尚未确定，分片会继续保留；
  `First: true` 或 offset 0 可建立起点。没有显式起点的高 offset 对象，
  会保守地保留到 `CloseStream`/`CloseAll`，避免把缺失前缀误当成对象开头。
- `StreamFin` 或 `CloseStream` 会封口该 stream 的所有剩余对象，并按
  `ObjectSeq` 排序返回。对象内仍有空洞时返回 `Complete=false` 和
  `Missing`，不会把不完整字节伪装成可解码对象。
- 流关闭后到达的分片返回 `ErrStreamClosed`；已交付对象再次写入返回
  `ErrObjectComplete`。
- 纯 FIN 记录不会创建空对象。

## 重叠写

默认策略是 `RejectConflicts`：

- 内容相同的重叠重传会去重并接受，不会重复拼接字节；
- 同一对象同一 offset 出现不同内容时返回 `ErrOverlapConflict`，对象状态
  保持写入前不变。

确有需要时可选择 `NewestWins` 或 `OldestWins`：

```go
r := quicmedia.New(quicmedia.WithOverlapPolicy(quicmedia.NewestWins))
```

## 验证

```bash
go test ./...
go vet ./...
```

测试覆盖同 stream 不同对象、同 offset 不同对象/stream、乱序分片、末片先到、
相同与冲突重叠写、三种重叠策略、FIN 封口、对象内缺口、乱序完成和关闭后写入。
