# 离线 ClearKey 播放会话

这个模块解决离线播放器中的设备时钟回拨问题：许可是否有效只取决于不会回退的可信时间，不取决于可被修改的墙钟。实现只使用 Go 标准库。

## 安全边界

- `MonotonicClock` 把 `time.Now()` 的单调部分与墙钟观察配对。它输出的 `ClockReading.Effective` 单调不减，许可与缓存判定只能使用该字段。
- `ClockCheckpoint` 保存可信时间下界。进程重启或墙钟回拨后，使用 `OpenMonotonicClock` 恢复，旧许可不会因墙钟回到过去而复活。
- `License.StartsAt` 和 `License.ExpiresAt` 是包含端点的许可边界。宽限只来自 `License.GracePeriod` 与 `GracePolicy.MaxGrace` 的较小值；零值策略不宽限。
- 时钟异常与续期是两个独立事实。`LicenseDecision.ClockAnomaly`/`SessionDecision.Renewed` 分别报告它们。墙钟移动、重复读取旧许可或反复修改设备时间都不会触发续期。
- `SessionManager.Renew` 只接受显式的后继许可，并要求同一会话、更高 `Generation`、不早于旧的 `IssuedAt`、更晚的 `ExpiresAt` 和不同的许可 ID。
- `SampleCache` 为每个 sample 保存自己的许可快照与有效期。读取时逐 sample 使用可信时间检查；续期后的新许可不能复活旧 sample。

## 接入示例

```go
policy := clearkey.ValidationPolicy{
	Grace: clearkey.GracePolicy{
		MaxGrace: 2 * time.Minute,
		// 默认情况下，设备时钟异常时不允许使用宽限。
		AllowWithClockAnomaly: false,
	},
	StartTolerance: 30 * time.Second,
}

clock, loaded, err := clearkey.OpenMonotonicClock(
	clearkey.NewSystemMonotonicSampler(),
	checkpointStore, // 实现 LoadClock/SaveClock；无记录时返回零值
	clearkey.ClockOptions{BackwardTolerance: 5 * time.Second},
)
if err != nil {
	return err
}
if !loaded {
	// 首次启动也需要尽快保存检查点。
	_ = clock.SaveCheckpoint(checkpointStore)
}

sessions, err := clearkey.NewSessionManager(clock, policy)
if err != nil {
	return err
}

license := clearkey.License{
	ID:          "license-1",
	SessionID:   "offline-session-1",
	ContentID:   "movie-1",
	StartsAt:    startsAt,
	ExpiresAt:   expiresAt,
	IssuedAt:    issuedAt,
	GracePeriod: 90 * time.Second,
	Keys: []clearkey.ClearKey{
		{KID: "kid-1", Key: keyBytes},
	},
}
if err := sessions.Activate(license); err != nil {
	return err
}

key, decision, err := sessions.Key(license.SessionID, "kid-1")
if err != nil {
	// errors.Is(err, clearkey.ErrLicenseExpired)
	// errors.Is(err, clearkey.ErrClockAnomaly)
	return err
}
_ = key
_ = decision // 包含 Effective、State、InGrace、Reason、Renewed

cache, err := clearkey.NewSampleCache(clock, policy)
if err != nil {
	return err
}
if err := cache.Put(license, clearkey.CachedSample{
	ID:    "sample-42",
	KeyID: "kid-1",
	Data:  encryptedSample,
	// ValidFrom/ValidUntil 留空时继承该许可边界。
}); err != nil {
	return err
}

sample, err := cache.Get("sample-42")
if err != nil {
	// 每个 sample 都重新按自己的许可快照判定。
	return err
}
_ = sample.Data
```

续期必须来自新的许可获取结果，而不是设备时间变化：

```go
err := sessions.Renew("license-1", clearkey.License{
	ID:          "license-2",
	SessionID:   "offline-session-1",
	ContentID:   "movie-1",
	StartsAt:    startsAt,
	ExpiresAt:   renewedExpiresAt,
	IssuedAt:    renewedIssuedAt,
	Generation:  2,
	GracePeriod: 90 * time.Second,
	Keys:        renewedKeys,
})
```

## 判定规则

许可判定使用 `[StartsAt-StartTolerance, ExpiresAt+effectiveGrace]`。`effectiveGrace` 为零时不进入宽限。达到宽限上限后，即使墙钟仍显示许可期内也会拒绝。

若可信时间已超过 `ExpiresAt`，`Reason` 为 `expired`，同时 `ClockAnomaly` 可能为真。宽限期内出现 `ClockWallRollback` 或 `ClockMonotonicReset` 时，默认返回 `grace_denied_clock_anomaly`；只有明确设置 `AllowWithClockAnomaly` 才允许。

缓存判定先校验该 sample 固化的许可快照，再校验 `ValidFrom`/`ValidUntil`。sample 的结束时间可以早于许可结束时间，此时该 sample 会先失效；只有 sample 恰好以许可 `ExpiresAt` 为结束时间时，许可宽限才延伸到这个 sample。

`CheckpointStore` 必须原子写入。丢失较新的检查点会削弱重启后的回拨保护。许可获取与签名验证属于上层信任边界，本模块假定传入的 `License` 已经验证。

## 验证

```sh
go test -race ./...
go vet ./...
```
