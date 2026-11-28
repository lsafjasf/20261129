# HEVC MCTS sub-bitstream auditor

一个只依赖 Go 标准库的 HEVC Annex B 分析/抽流工具。它不会按 tile 坐标裁切码流，
而是解析参数集、MCTS SEI、extraction info SEI 和 slice 头，验证某个 MCTS 是否
真的可以成为独立解码的子流。

## 为什么不能按 tile 坐标裁切

`slice_segment_address` 是 CTB raster-scan 地址，不是 tile 地址。tile 内的 CTB
顺序、非均匀 tile 尺寸、slice 是否跨越 tile 边界、首片标志、入口点以及
`loop_filter_across_tiles_enabled_flag` 都会影响可抽流性。仅删除坐标范围外的
NAL 会留下：

- 仍引用完整画面的 SPS/PPS；
- 未重置的 `first_slice_segment_in_pic_flag` 和旧 slice address；
- 同时包含 MCTS 内外 tile 的 slice；
- 跨 MCTS 边界的环路滤波/WPP 同步问题；
- 从非 IRAP 帧开始、依赖已丢弃参考帧的 open-GOP 片段。

本工具会拒绝这些情况，而不是产生一个“看起来可解码”的错误子流。

## 构建和使用

```sh
go build -o bin/mcts ./cmd/mcts

# 解析 SPS/PPS/SEI/slice，并审计指定 MCTS
bin/mcts inspect --mcts-id 7 full.h265

# 严格检查：MCTS 边界、首片、覆盖率、IRAP/恢复点、替换参数集
bin/mcts verify --mcts-id 7 --check-extract full.h265

# 仅当 type 158 提供匹配的替换 VPS/SPS/PPS 时才抽流
bin/mcts extract --mcts-id 7 -o tile7.h265 full.h265

# 验证抽出的 Annex B 是否具备独立画面结构
bin/mcts verify tile7.h265

# JSON 输出，便于流水线使用
bin/mcts inspect --json --mcts-id 7 full.h265
```

也支持 stdin 输入（文件写 `-`）。`extract` 必须显式指定 `--mcts-id` 或
`--mcts-index`；没有“按 tile 坐标裁切”的入口。

`inspect` 默认要求存在 MCTS SEI；纯结构检查可加
`--require-mcts=false`。`verify` 和 `extract` 在发现审计错误时返回非零退出码。

## 解析与验证内容

- SPS：profile/tier/level、图像尺寸、裁剪窗口、chroma、bit depth、CTB 尺寸、
  short-term RPS、temporal MVP、SAO、VUI 存在性和 SCC 扩展。
- PPS：tile 行列数、非均匀宽高、`loop_filter_across_tiles`、
  `pps_loop_filter_across_slices`、deblocking、WPP、dependent slice segment、
  参考列表修改和 slice header extension 开关。
- SEI：
  - type 139 `temporal_motion_constrained_tile_sets`
  - type 158 `mcts_extraction_info_sets`，包括内嵌替换 VPS/SPS/PPS
  - type 159 `mcts_extraction_info_nesting`
  - type 6 `recovery_point`
- Slice：首片标志、dependent 标志、`slice_segment_address`、
  POC/RPS、参考列表、SAO/deblock/loop-filter 开关、WPP entry points 和
  完整 header 对齐位置。
- CTB 映射：按 HEVC 6.5.1 建立 raster-scan ↔ tile-scan 双向映射，再检查
  slice 的实际 CTB/tile 覆盖范围。

## 关键诊断

| Code | 含义 |
| --- | --- |
| `SLICE_CROSSES_MCTS` | 一个 slice 同时覆盖目标内外 tile，无法安全拆分 |
| `MCTS_FIRST_SLICE` | 首个保留 slice 不是 MCTS 区域的首个 CTB |
| `MCTS_COVERAGE` | 某帧没有覆盖完整 MCTS 区域 |
| `MCTS_DEPENDENT_START` | 子流起始 slice 依赖外部独立 slice |
| `MCTS_TILE_STRUCTURE` | 不同帧/PPS 的 tile 结构不一致 |
| `MCTS_FILTER_ACROSS_TILES` | MCTS 边界仍启用跨 tile 环路滤波 |
| `MCTS_REPLACEMENT_MISSING` | 缺少 type 158 替换参数集，拒绝坐标裁切 |
| `RESYNC_MISSING_IRAP` | 子流起点没有 IRAP，恢复点不能重置起始参考状态 |
| `RESYNC_RASL` | CRA 后的 RASL 帧可能引用抽流外的历史帧 |
| `RESYNC_ENTRY_POINTS_MISSING` | WPP 已启用但 slice 没有对应重同步入口点 |

## 安全抽流流程

`extract` 实现的是规范里的语义抽取，而不是坐标删除：

1. 用 type 139 选择 `mcts_id`/MCTS index，并展开 tile rectangle。
2. 用 slice address 与 tile-scan 覆盖判定，拒绝任何跨越 MCTS 边界的 NAL。
3. 用 type 158 的替换 VPS/SPS/PPS 生成新参数集；要求替换 SPS 尺寸与目标
   区域一致，替换 PPS CTB 数一致。
4. 为每帧重置首片标志，压缩保留的 CTB 顺序并重写
   `slice_segment_address`，同时重建 slice header 的 byte alignment。
5. 写文件前重新解析并审计生成的码流；失败则不落盘。

如果编码器只写“支持 MCTS”的声明、却没有提供可用的提取信息或存在跨边界
slice，工具会明确失败，不会输出一个仍依赖外部区域的伪子流。

## 限制

MCTS SEI 的语义还约束运动矢量不得引用集合外样本。仅凭语法和 slice 头无法
逐块证明 compressed motion vectors 的取值；要证明这一点，需要解码器的 MCTS
一致性/逐样本 hash 验证。本工具会验证所有可在 NAL、参数集、SEI 和 slice
地址层确认的独立解码条件，并对环路滤波等边界风险给出诊断。

## 测试

```sh
go test ./...
go vet ./...
```

测试会构造 2×2 tile 的 Annex B 流，验证：SPS/PPS 解析、非坐标式 tile 映射、
MCTS 跨界 slice 拒绝、边界滤波告警、缺少替换参数集拒绝，以及单 tile 安全
抽流后的重新解析。
