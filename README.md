# dnxprobe

严格推导 DNxHD / DNxHR 的实际格式，并为合成器给出保守的解码内存预算。它不只信
profile 名称：位深、色度采样和 alpha 分别从 VC-3 码流头部读取，再与 QuickTime
或 MXF 容器声明交叉校验。任何冲突都会返回错误，不会回退到“最高档”假设。

## 用法

```bash
go run ./cmd/dnxprobe clip.mov
go run ./cmd/dnxprobe -json -surface rgba16f -workers 4 -queue 2 batch/
go test ./...
```

目录参数会递归查找 `.mov`、`.qt`、`.mp4`、`.m4v`、`.mxf`、`.dnx`、
`.dnxhr`、`.vc3`。只要有一条失败，CLI 仍会检查其余文件，但最终退出码为 1。

常用参数：

- `-surface native|rgba8|rgba16f`：把合成器表面计入峰值，默认 `native`。
- `-workers N`：并发解码 worker 数，默认 1。
- `-queue N`：worker 外排队帧数，默认 0。
- `-alignment N`：平面 stride 对齐，默认 256 字节。
- `-safety N`：额外安全余量百分比，默认 25。
- `-json`：输出 JSON 数组；`-pretty` 只影响 JSON 格式。

库入口是 `ProbeFile(path, EstimateConfig)` 和 `ProbeReaderAt(...)`。结果中的
`Container` 保留容器独立声明，顶层字段则是校验后的最终格式。

## 字段来源

码流字段（SMPTE ST 2019-1 / VC-3）：

- `CID`：`0x28`，决定 `DNxHR 444/HQX/HQ/SQ/LB` 或具体 DNxHD 档位。
- `bit_depth`：`0x21` 高 3 位，1=`8-bit`、2=`10-bit`、3=`12-bit`。
- `chroma_sampling`：`0x2C` 的 SSC，0=`4:2:2`、1=`4:2:0`、2=`4:4:4`。
- `alpha`：`0x07` 的 ALP；LLA 表示 CID 1270 的 RLE alpha，否则为 DCT alpha。
- 其他一致性字段：header version、FFE、SSC/CLF、PMA、宏块扫描表、payload 起点。

QuickTime / ISO-BMFF：

- `AVdh` 表示 DNxHR，`AVdn` / `AVd1` 表示 DNxHD。
- `ADHR` 或 `ARES` 中的 CID 与码流 CID 精确比对。
- sample entry 宽高与最终帧高比对；depth 32 表示 alpha，24 表示无 alpha。
- 首个视频 sample 由 `stco`/`co64`、`stsz` 定位。

MXF：

- CDCI 描述符的 `ComponentDepth`、`HorizontalSubsampling`、
  `VerticalSubsampling` 与码流位深/色度精确比对。
- DNxHR Picture Essence Coding UL 映射到 CID 后再与码流比对。
- RGBA 描述符声明 alpha；CDCI 不声明 alpha 时不会擅自假定为无 alpha。

DNxHR 档位与位深/色度的组合也按标准约束检查，例如 HQX 只允许 10/12-bit
4:2:2，LB 只允许 8-bit 且不能带 alpha。冲突统一返回
`*dnxprobe.InconsistencyError`。

## 资源估算

估算使用已校验的实际格式，不使用 profile 的理论最大档：

- 8-bit 每样本 1 字节；10/12-bit 每样本保守按 2 字节。
- Y/Cb/Cr 平面按 SSC 计算尺寸；alpha 按全分辨率附加。
- stride 默认按 256 字节向上对齐，行数按 16 向上对齐。
- 每个 worker 计 2 个 native surface、最大压缩帧和 16 MiB 固定开销。
- 队列中的 native/surface 帧单独计入。
- 若选择 `rgba8`/`rgba16f`，转换后的合成表面也计入。
- 最后再加 25% 安全余量。

`native_frame_bytes` 是单帧 native 解码表面；`safe_peak_bytes` 是所选 worker、
队列和表面配置下的总峰值预算。尺寸或乘法溢出会直接报错。

## 边界

- 默认只验证首个视频 coding unit；规范要求同一码流格式保持一致。
- 当前支持普通 QuickTime/ISO-BMFF 与 MXF OP1A/OP-Atom 的 KLV 布局，不支持
  fragmented MP4、加密 MXF 或独立 alpha 轨道。
- `alpha: true` 表示码流确实声明了 alpha；调用方仍需确认所用解码器能输出 alpha。
