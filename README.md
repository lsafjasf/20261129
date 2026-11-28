# keyframereq

视频接收端的关键帧请求策略。它解决的是：参考帧损坏后，画面会沿预测链持续花屏，
但同时又不能在每个损坏包上重复发送 PLI。

包只负责决策和审计，不绑定具体传输。调用方可把 `Decision.Action` 映射为
RTCP PLI（或所用协议的 `request-keyframe`）。

## 决策规则

- 损坏帧 `IsReference=true`：立即请求关键帧，因为后续帧会继续引用它。
- 当前帧引用了已知损坏帧：立即请求，即使当前帧自身 `Corrupt=false`。
- 损坏帧不是参考帧：至少连续损坏 `BadFramesToRequest` 帧后才请求。
- 播放缓冲低于 `LowBufferMargin`：连续坏帧阈值减一。
- 播放缓冲低于 `CriticalBufferMargin`：任意损坏立即请求。
- 两次请求之间至少间隔 `MinRequestInterval`；同一损坏周期内不会逐包请求。
- 请求后到期仍未恢复则复测；复测采用指数退避。
- 低缓冲将复测缩短到最小间隔/低缓冲上限；深参考链也会缩短复测时间。
- 收到干净关键帧后恢复，清空损坏参考链，并记录恢复帧。

“损坏周期”从第一帧损坏开始，到干净关键帧或下一次明确恢复为止。损坏包持续到来时，
最多按复测计划发送 PLI，不会在每帧上发送。

## 用法

```go
controller := keyreq.New(keyreq.Config{
	MinRequestInterval:   500 * time.Millisecond,
	InitialRetryDelay:    400 * time.Millisecond,
	MaxRetryDelay:        4 * time.Second,
	BadFramesToRequest:   3,
	LowBufferMargin:      600 * time.Millisecond,
	CriticalBufferMargin: 150 * time.Millisecond,
})

decision := controller.Observe(keyreq.Frame{
	ID:           frameID,
	At:           elapsed,
	Keyframe:     isKey,
	Corrupt:      decodeFailed,
	IsReference:  mayBeReferenced,
	References:   referencedFrameIDs,
	BufferMargin: playbackHeadroom,
})
if decision.ShouldSend() {
	sendPLI()
}
```

时间由调用方给出，便于测试和确定性回放。`At` 应单调递增；传入更早的时间时按上一次
时间处理。即使没有新帧可解，也要按 `Decision.RetryIn` 驱动一次定时器：

```go
decision := controller.Tick(elapsed, currentBufferMargin)
if decision.ShouldSend() {
	sendPLI()
}
```

`Observe`/`Tick` 返回的 `ActionRequest` 表示损坏周期内第一次发送，
`ActionRetest` 表示复测。`RetryIn` 是距离下一次复测的时间。

## 审计

`Events()` 按发生顺序返回每次 PLI 和恢复帧：

```go
for _, event := range controller.Events() {
	switch event.Kind {
	case keyreq.EventRequest:
		// Attempt、Reasons、BadFrames、ReferenceDepth、BufferMargin、RetestAfter
	case keyreq.EventRecovery:
		// FrameID 即恢复关键帧，Requests/Outage 描述本次故障
	}
}

state := controller.Pending()
```

`Event.Reasons` 包括参考帧损坏、引用传播、连续坏帧、缓冲压力和复测超时。
`Pending` 可暴露给监控，用于观察当前损坏周期是否仍未闭环。

## 验证

```sh
go test -race ./...
go vet ./...
```
