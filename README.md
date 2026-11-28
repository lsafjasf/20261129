# VP9 超帧边界修复

这个 Go 包按 VP9 superframe index 的真实布局解析单个 RTP/WebM payload，
不会把后一包的数据补进缺失子帧。

## 格式要点

- 尾部 marker 高 3 位为 `110`，低 3 位存 `frames_minus_1`。
- bit 3..4 存 `bytes_per_framesize_minus_1`，索引总长是
  `2 + frames * sizeBytes`。
- 每帧长度按**小端**存储；索引首尾各有一个相同 marker。
- 帧首字节中 `show_existing_frame` 是 bit 3，普通帧的 `show_frame`
  是 bit 1；任一位为 1 都表示该子帧最终可见。

## 行为

`Parse` 接收**一个包边界内**的 payload，并返回：

- 索引声明的帧数、长度宽度和全部声明长度；
- 实际完整子帧及其 `Offset`、`Size`、显示标志；
- 截断帧序号、截断偏移、声明字节数、可用字节数和缺失字节数；
- 声明的最后一个子帧之后仍有数据时，返回 `ErrUnexpectedPayload`，
  并记录多余数据的起点和长度。

索引声明 3 帧但实际只够 2 帧时，返回前 2 帧和
`ErrTruncated`。`Repack` 只重写索引，输出合法的 2 帧 superframe；
子帧字节完全保留，所以最后一帧的 `show_frame` /
`show_existing_frame` 语义不会被翻转或猜测。若整帧可见子帧已经丢失，
直接把隐藏帧的 `show_frame` 置 1 会改变普通帧头字段解析，因此不这样做。

## 使用

```go
parsed, err := vp9superframe.Parse(packetPayload)
if errors.Is(err, vp9superframe.ErrTruncated) {
    // parsed.Frames 是截断点前的完整帧，parsed.Truncation 是精确切点。
    repaired, repackErr := vp9superframe.Repack(parsed)
    _, _ = repaired, repackErr
}
```

检查真实文件：

```sh
go run ./cmd/vp9superframe payload.bin
go test -v ./...
```

检查命令输出 JSON，包含每帧长度、可见标志、截断位置和末个可见帧。
