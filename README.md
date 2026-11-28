# 20261129

Repository initialized for 20261129.

## livewindow

直播滑动窗口的媒体序号可解析性检查（Go 模块，包名 `livewindow`）。

- `Window` 跟踪可用窗口 `[first, next)`，通过 `Publish` / `EvictBelow` / `MarkMissing` 维护。
- `StatusOf` 区分四种状态：`resolvable`、`aged-out`（已老化被逐出窗口）、`missing`（窗口内真实缺失的缺口）、`not-yet-available`。
- `CheckReference` 检查字幕、章节等引用资源：任一分片缺失判 `broken`，仅有老化分片判 `stale`，缺失不会被老化掩盖。
- `PlanResume` 为恢复中的客户端计算安全续播位置：钳制到窗口边缘、跳过缺口，并给出必须丢弃的引用 ID，保证客户端绝不请求不存在的历史对象。

```sh
go test ./...
```
