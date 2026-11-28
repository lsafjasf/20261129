# bdavchapter

校验 BDAV / BDMV 的 CLPI `EP_map` 是否与 M2TS 中实际的 PES access unit
一致，并把 playlist 章节点解析为具体的 source packet、文件偏移和媒体时间。
实现只使用 Go 标准库。

它解决的核心问题是：CLPI 里的索引时间或包偏移与 clip 实际 access unit
不一致时，章节跳转会落到错误的 AU，字幕/画面因此延迟。工具不盲信索引，
而是扫描 clip 的 PES 起始包，用实际 PTS 交叉验证。

## 用法

直接指定文件：

```sh
go run ./cmd/bdavchapter \
  -clpi BDMV/CLIPINF/00001.clpi \
  -clip BDMV/STREAM/00001.m2ts \
  -playlist BDMV/PLAYLIST/00000.mpls
```

也可以给出 BDMV/BDAV 目录，自动寻找含 entry mark 的 playlist，并从第一个
章节所属的 playitem 定位 clip/CLPI：

```sh
go run ./cmd/bdavchapter -json /path/to/BDMV
```

常用参数：

- `-json`：输出完整 JSON（校验流、问题列表、章节映射）。
- `-verify-only`：只验证 EP-map，不解析章节。
- `-pid N`：指定视频 PID；默认从 CLPI ProgramInfo 选择主视频。
- `-packet-size 192|188`：默认自动识别 M2TS 或裸 MPEG-TS。
- `-chapter-time T`：无 playlist 时添加一个测试章节点，可重复。
  `T` 可为 45 kHz tick 整数或 `HH:MM:SS.mmm`。

只要有校验错误或章节无法建立映射，退出码为 1；输入/语法错误为 2。

## 校验规则

CLPI 解析：

- 按 CLPI 规范解析 ClipInfo、SequenceInfo、ProgramInfo、CPI 和 ClipMark。
- EP-map 的 coarse/fine 表按位读取，恢复
  `PTS = (coarse & ~1) << 18 | fine << 8` 和
  `SPN = (coarse & ~0x1FFFF) | fine`。
- 检查 coarse 引用、表边界、PTS/SPN 单调性、重复点、越界 SPN 和
  I-picture 结束偏移。

M2TS 实际索引：

- 逐个扫描 192-byte BDAV source packet（或 188-byte 裸 TS）。
- 从 `payload_unit_start_indicator` 的 PES 起始包读取 90 kHz PTS/DTS。
- 保留精确 SPN、字节偏移、PID 和 PES 流 ID。

交叉校验：

- EP-map 的 SPN 必须正好是实际 PES 起始包，且 PID 一致。
- EP-map 的 45 kHz PTS（乘 2 后）必须与实际 PES PTS 相符。
- CLPI 声明的 source packet 数与实际包数必须一致。
- 所有错误都带稳定 `code`，例如 `ep_spn_not_access_unit`、
  `ep_timestamp_mismatch`、`clip_packet_count_mismatch`。

## 章节映射

playlist 的 entry mark 类型为 1，其 `time` 是 clip 的 45 kHz 展示时间。
映射步骤：

1. 在目标视频 PID 的 EP-map 中查找时间不晚于章节点、且最接近它的入口。
2. 检查该入口 SPN 对应的 PES 起始包及 PTS。
3. 若索引有效，直接使用该 AU；若索引错误，则从实际扫描索引中选择时间
   不晚于章节点的最近 AU，并在报告中标记 `corrected=true` 和
   `chapter_index_corrected`。
4. 输出目标时间、EP-map 时间、实际媒体时间、SPN、字节偏移和 90 kHz PTS。

若 EP-map 完全缺失、目标早于第一个索引点，或目标之后没有可用索引，调用
直接返回 `ErrEPMapMissing` / `ErrChapterNotIndexed`。**绝不会自动把 SPN
置为 0 或跳回文件开头。**

## 库 API

```go
clpi, err := bdav.OpenCLPI("00001.clpi")
clip, err := bdav.OpenClip("00001.m2ts", bdav.ScanOptions{})
report := bdav.Verify(clpi, clip, bdav.DefaultVerifyOptions())

pl, err := bdav.OpenMPLS("00000.mpls")
chapters, err := bdav.ResolvePlaylistChapters(
    pl, clpi, clip, "00001", bdav.ChapterOptions{})
```

低层入口包括 `ParseCLPI`、`ParseMPLS`、`ScanClip`、`ResolveChapters`。
`MediaTime` 统一使用 BDAV 45 kHz tick；PES 的 90 kHz PTS 通过
`PTS90.MediaTime()` 转换。

运行测试：

```sh
go test ./...
```
