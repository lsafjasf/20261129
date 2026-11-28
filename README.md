# ttxrecover

从 MPEG-2 广播 TS 中恢复 EBU Teletext 字幕页。实现仅使用 Go 标准库，
支持 188 字节 TS、192 字节 M2TS 和 204 字节 RS 包。

## 快速开始

```sh
go test ./...
go run ./cmd/ttxscan testdata/subtitles.ts
go run ./cmd/ttxscan testdata/bad_pes.ts
```

`ttxscan` 输出 JSON。也可以显式指定 PID 或包大小：

```sh
go run ./cmd/ttxscan -pid 256 -packet-size 188 capture.ts
```

## API

```go
report, err := teletext.Decode(reader)
if err != nil {
    log.Fatal(err)
}
for _, page := range report.Pages {
    fmt.Println(page.Number, page.Subcode, page.Rows)
}
if bad, ok := report.FirstErroneousPES(); ok {
    fmt.Println("first bad PES:", bad.Number, report.FirstError.Reason)
}
```

`PESNumber` 从一开始计数，`PESIndex` 从零开始计数。`FirstError` 同时给出
PID、TS 包序号和字节偏移，解析错误还保留 data unit 序号与 line offset。

## 处理规则

- 按 PID 重组 PES；一个 data unit 可以跨多个 TS 包，不能被中间包边界截断。
- 没有 PES 长度时在下一个 PUSI 或 EOF 收口；长度不匹配会记录
  `truncated-pes` 或 `pes-length`。
- data unit 不跨 PES 边界。截断 unit 只影响当前 PES，下一 PES 独立解析。
- 页状态以 `(PID, magazine, page number, subcode)` 为键，因此双页、子页和
  并行 magazine 不会互相覆盖。
- `C4` 生效时清空旧行；`C4` 未置位时保留旧行，适合滚动字幕的增量更新。
- 解析 `C5`/`C6`/`C7`/`C8`/`C9`/`C10`/`C11` 及 national option 位；
  `C10` 同时映射为 `Page.Hidden`。行内 `0x18` conceal 也记录为 hidden。
- 支持 PES 字节位序与 VBI 位序的 framing code，并纠正单比特 Hamming 8/4
  错误；双比特错误和 parity 错误会记入 PES 错误。

## 二进制夹具

`testdata/subtitles.ts`（1692 字节）包含：

- page 888 subcode 1 的滚动更新；
- page 889 与 page 888 subcode 2 的独立状态；
- C10 隐藏页与 `C4` 擦除；
- 一个跨两个 TS 包的 Teletext data unit。

`testdata/bad_pes.ts`（752 字节）的第 3 个 PES 在 data unit 内截断，第 4 个
PES 仍可恢复正常页行。夹具由标准库生成器维护：

```sh
go generate ./...
```
