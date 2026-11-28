# cmafrange

精确解析、审计并修复 HLS/CMAF 字节区间。支持同一清单中十进制与
`0x` 前缀十六进制混写，所有计算使用 `uint64` 且检查溢出。

## 能力

- 支持 HLS `#EXT-X-BYTERANGE:<length>[@<offset>]`、`#EXT-X-MAP` 和
  `#EXT-X-PART` 的 `BYTERANGE` 属性。
- 同时支持 `bytes=<first>-<last>` 和 `<first>-<last>` 两种闭区间写法。
- 区间统一为半开区间 `[offset, offset+length)`。
- 按 URI 分组检测溢出、越界、重叠和区间之间的空洞。
- 扫描顶层 ISO BMFF 盒子，返回每个区间相交的 `moof`、`mdat` 绝对位置和
  fragment 序号；支持 32/64 位盒子长度及 `size == 0`。
- 以实际 `moof ... mdat` 边界重建清单区间。修复只替换清单中的区间文本，
  媒体文件只读，绝不改写载荷。

## 使用

```bash
go build -o cmafrange ./cmd/cmafrange

# 审计；有问题时退出码为 2
./cmafrange -manifest playlist.m3u8 -media media.mp4

# 输出 JSON 详情，包括 moof/mdat 偏移
./cmafrange -manifest playlist.m3u8 -media media.mp4 -json

# 修复到新清单，原清单和媒体保持不变
./cmafrange -manifest playlist.m3u8 -media media.mp4 \
  -fix -out playlist.fixed.m3u8
```

一个清单引用多个 URI 时，默认相对于清单目录解析本地路径；也可显式映射：

```bash
./cmafrange -manifest playlist.m3u8 \
  -map 'video.mp4=/data/video.mp4' \
  -map 'init.mp4=/data/init.mp4'
```

`-media <path>` 会把所有 URI 指向同一文件，适合单个 CMAF 文件内的
byte-range 子分片。远程 URL 不会自动下载，需用 `-map` 指向本地副本。

退出码：

- `0`：审计无问题，或修复后无剩余问题。
- `1`：参数、I/O、清单语法或媒体结构错误。
- `2`：检测到问题，或修复存在无法可靠推导的区间。

## 修复规则

修复器从媒体中提取每个 `moof` 至其后 `mdat` 的完整 span，并仅在
“媒体子分片数量 == 清单区间数量”时一一重建。数量不一致、缺少
`moof`/`mdat` 或存在多个初始化区间时，不会猜测，而是在 JSON 的
`repair.unresolved` 中报告。`EXT-X-MAP` 的区间从文件开头重建到首个
fragment 之前。

修复后的值使用十进制规范形式。除区间值以外，播放列表的标签、顺序、
换行符和空白均保持不变。CLI 会拒绝将 `-out` 指向任何已解析的媒体文件；
路径比较同样会识别符号链接和硬链接。

## 库接口

```go
playlist, err := byterange.ParsePlaylist(data)
report, err := byterange.AuditPlaylist(playlist, func(uri string) (byterange.Media, error) {
    // 返回只读 io.ReaderAt 和文件长度
})
repair, err := byterange.RepairPlaylist(playlist, resolve)
fixed := playlist.Render()
```

核心类型为 `ByteRange{Offset, Length}`；`End()` 返回排他结束位置并检查
`uint64` 溢出。`CheckRanges(size, ranges)` 可单独用于区间集合审计。

## 验证

```bash
go test ./... -count=1
go vet ./...
```

测试覆盖混合进制解析、隐式偏移、CRLF 保留、重叠/空洞/越界、合成 CMAF
盒子映射、清单修复、媒体字节不变和 CLI 输出路径保护。
