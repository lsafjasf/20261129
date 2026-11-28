# AV1 OBU 切片依赖分析与可播放前缀重建

该 Go 模块在不做熵解码、不生成画面的前提下，解析 AV1 OBU、frame header
和 tile group，建立 OBU → frame → tile 依赖表，定位最早破坏完整帧的网络切片
边界，并重建只包含完整帧的 OBU 前缀。

## 能力

- 逐位解析 OBU 头、sequence header、frame header 至 film grain，并读取
  `tile_info`、tile group 头和 tile 长度。
- 支持 OBU 跨任意网络切片；以 `NetworkSlice` 的累积结束偏移作为边界。
- 依赖表中保留 OBU、frame、tile 的字节范围和来源切片，以及 sequence/参考帧依赖。
- 重复 frame header、完全相同的重复 tile group 会被标记并可去重。
- 截断 metadata 只产生 warning 并丢弃，不会单独破坏后续完整帧。
- 缺失 tile、冲突 tile、截断的 frame/frame header 才会使 frame 不完整。
- `FirstBreak` 指向最早导致 frame 不完整的边界。
- 前缀重建从首个完整关键帧开始，止于首个损坏帧之前；不调用解码器。

## 使用

```go
slices := []av1prefix.NetworkSlice{
    {ID: "s0", Data: part0},
    {ID: "s1", Data: part1},
}

report := av1prefix.AnalyzeSlices(slices)
if report.FirstBreak != nil {
    fmt.Printf("break after slice %d, frame %s: %s\n",
        report.FirstBreak.BoundaryIndex,
        report.FirstBreak.FrameID,
        report.FirstBreak.Reason)
}

for _, obu := range report.OBUs {
    fmt.Println(obu.ID, obu.Type, obu.FrameID, obu.TileIDs, obu.DependsOn)
}
for _, frame := range report.Frames {
    fmt.Println(frame.ID, frame.Complete, frame.TileIDs, frame.DependsOn)
}

prefix, err := av1prefix.RebuildPlayablePrefix(slices)
if err != nil {
    log.Fatal(err)
}
os.WriteFile("prefix.obu", prefix.Data, 0o644)
```

`Report.Boundaries[i]` 是第 `i` 个切片结束处的绝对字节偏移。
`Break.BoundaryIndex == i` 表示切到第 `i` 个切片后已无法得到完整帧。
最后一个切片也可成为破坏边界。

单码流可直接使用 `Analyze(data)`、`RebuildPlayablePrefixBytes(data)`。
`Report.DependencyTables()` 返回显式的 `OBUs/Frames/Tiles` 三级视图。

## CLI

```bash
go run ./cmd/av1prefix inspect stream.obu
go run ./cmd/av1prefix inspect -json stream.obu
go run ./cmd/av1prefix repair stream.obu -o prefix.obu
```

`repair` 输入为已拼装的 OBU 码流；库接口支持带切片边界的输入。

## 判定规则

- 同一 frame 的完整 tile 集合为 `0..TileCols*TileRows-1`。
- 完全相同的 tile group 只计一次；冲突的 tile 数据使 frame 损坏。
- 截断 metadata 是非图片依赖，因此不参与 `FirstBreak`。
- 截断的 frame header、frame OBU 以及缺失 tile 会破坏对应 frame。
- 重建只复制原始 OBU 字节，不重写 payload，也不执行图像解码。
- 返回前会重新分析生成的前缀，要求所有 frame 完整且无 breaking boundary。

## 测试

```bash
go test ./...
```

`testdata/base.obu` 是固定 AV1 码流，来源命令：

```bash
ffmpeg -f lavfi -i testsrc2=size=128x64:rate=2 -frames:v 3 \
  -c:v libaom-av1 -cpu-used 8 -crf 40 -g 4 -tiles 2x1 \
  -f ivf base.ivf
```

测试将 IVF 中的 temporal unit 拼成 `base.obu`，并构造重复 tile group、
截断 metadata、缺失后续 tile 的切片序列。固定夹具 SHA-256：

```text
2b84f2e99293a7e4125b8e9b4917f529dd970e86d8f1233557bafe76ad8ddded
```

固定前缀还额外通过 libdav1d/ffmpeg 实际解码验证：损坏场景重建为 1 帧，
metadata-only 损坏场景重建为 3 帧。
