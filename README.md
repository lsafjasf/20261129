# RTP 32 位时间戳回绕处理

`rtptime` 是一个只用 Go 标准库实现的 RTP 时间戳比较与解包库。它解决实时
音视频流经过 32 位时间戳回绕点时，差值突然从正数变成负数或巨大数的问题。

核心规则：

- 时间差使用 `uint32` 模减，例如 `0xfffffff0 -> 0x00000010` 的前进量是
  `32`，绝不会直接按普通整数相减得到负数；
- 32 位无符号时间戳可扩展为单调递增的 `uint64` 时间轴，支持连续多次回绕；
- 每个包都有可配置的最大合理前向间隔，超过限制的跳变会被拒绝；
- 恰好相差 `2^31` 时方向本身无法判断，会返回 `ErrAmbiguousDistance`；
- 乱序、半区间歧义和过大间隔的坏包都不会推进解包器状态，后续正常包仍可处理；
- 重复时间戳是合法的，会返回当前扩展时间戳。

## 使用

音视频流应各自维护一个 `Unwrapper`。RTP 时间戳的初始值和时钟频率彼此独立，
不能直接拿音频和视频的裸时间戳相减。

```go
const maxForward = uint32(9000) // 90 kHz 时钟下最多 100 ms 的前向间隔

audio, err := rtptime.NewUnwrapper(maxForward)
if err != nil {
	return err
}

extended, err := audio.Unwrap(rtpTimestamp)
if err != nil {
	if errors.Is(err, rtptime.ErrForwardGapTooLarge) ||
		errors.Is(err, rtptime.ErrOutOfOrder) {
		// 丢弃坏包；audio 的 last timestamp 保持不变。
		fmt.Println("drop packet:", err)
		return nil
	}
	return err
}

audioSeconds := float64(extended) / 90000
```

只需要无状态比较时：

```go
distance := rtptime.ForwardDistance(prevTS, currTS)

order, err := rtptime.Compare(currTS, prevTS)
// order > 0 表示 currTS 更新；err 为 ErrAmbiguousDistance 时不可判向。

delta, err := rtptime.CheckForwardInterval(prevTS, currTS, maxForward)
```

`NewUnwrapper` 的第二个参数以 RTP 时钟 tick 为单位，必须小于 `2^31`。
最大间隔应按实际协议设置，例如视频通常可允许数百毫秒，而不是无限大。

## 验证

```bash
go test ./...
go vet ./...
```

测试覆盖跨回绕比较、连续多圈解包、重复时间戳、乱序包、过大间隔、半区间
歧义、64 位溢出，以及坏包被拒绝后解包状态不被污染。
