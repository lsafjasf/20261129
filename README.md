# av1probe

AV1 序列中途换分辨率时，逐帧确定应使用的 frame size 和 sequence-header
参数集。实现只使用 Go 标准库。

## 使用

```sh
go run ./cmd/av1probe stream.ivf
go run ./cmd/av1probe -json stream.ivf
go run ./cmd/av1probe -check stream.ivf
```

输入可以是 IVF 文件、低开销（low-overhead）AV1 OBU 字节流，或从 stdin
读取的同类数据。`-json` 输出完整报告；`-check` 在发现非法切换时以状态 1
退出。

文本输出为每帧给出：

```text
frame tu=7 index=7 type=key size=128x96 codedWidth=128 render=128x96 config=2 parameter-set=sha256:...
```

- `size` 是 frame header 的 upscaled frame size。
- `codedWidth` 是应用 superres 后的编码宽度。
- `config` 是该帧所在 temporal unit 中有效的 sequence-header 代次。
- `parameter-set` 是该代次的 SHA-256，原始 sequence-header payload 在
  JSON 报告的 `parameterSets[].data` 中（base64）。

## 判定规则

- sequence header 内容改变即创建新配置代次，并立即清除旧引用帧。
- 新代次的第一个 frame 必须是 key frame；否则判为
  `config_without_key_frame`。
- 非 `show_existing_frame` 的尺寸变化必须由 key frame 发起；否则判为
  `resolution_without_key_frame`。
- 尺寸来源支持 `frame_size_override_flag`、从引用帧继承尺寸
  (`frame_size_with_refs`) 以及 `show_existing_frame`。
- 出错的帧仍输出其 header 可得到的尺寸和应使用的参数集，但
  `valid=false`，便于定位切换点。

## 库 API

```go
report, err := av1.Analyze(stream)
if err != nil {
    // OBU framing/input error
}
for _, frame := range report.Frames {
    fmt.Println(frame.Width, frame.Height, frame.ConfigGeneration)
}
```

`Analyze` 只把 OBU 封装错误作为 error 返回；码流语义问题记录在
`report.Issues`，可用 `report.Valid()` 检查。也可调用
`AnalyzeOBUs`、`AnalyzeTemporalUnits` 或 `SplitTemporalUnits` 分阶段处理。
