# 20261129

Repository initialized for 20261129.

## vvcsubpic — VVC(H.266)subpicture 审查与抽取工具（纯 Go）

从 VVC Annex B 码流中解析 SPS/PPS 的 subpicture 标识、slice 头中的
entry point、PH/RPL 的参考依赖，判定哪些 subpicture 与哪些图像组可以
独立输出，并抽取指定 subpicture 生成可独立解码的区域码流用于审片。

### 用法

```sh
go run ./cmd/vvcsubpic gen -o sample.vvc        # 生成固定样例码流（已随仓库提供）
go run ./cmd/vvcsubpic analyze sample.vvc       # 输出完整分析报告
go run ./cmd/vvcsubpic extract sample.vvc -subpic 10 -o sub10.vvc        # 独立码流（改写 SPS/PPS/slice 头）
go run ./cmd/vvcsubpic extract sample.vvc -subpic 10 -o sub10raw.vvc -raw # 原始子码流（仅过滤 slice）
go test ./...                                    # 回归测试
```

### 检查项

- **subpicture 标识**：`sps_subpic_info_present_flag`、数量、网格布局
  （含 `sps_subpic_same_size_flag` 推导）、`sps_subpic_id` 映射（SPS 或
  PPS 的 `pps_subpic_id_mapping_present_flag`）。
- **空间可抽取性**：`sps_subpic_treated_as_pic_flag=0` 的 subpicture
  帧间预测可能越界，不能独立输出；
  `sps_loop_filter_across_subpic_enabled_flag=1` 的 subpicture 环路滤波
  跨界，无法比特级精确抽取。
- **entry point**：`sps_entry_point_offsets_present_flag` 置位时解析
  slice 头的 `sh_num_entry_points_minus1` / `sh_entry_point_offset_minus1`，
  并按 tile/WPP 布局核对数量。
- **参考依赖**：PH 中的 `ph_recovery_poc_cnt`、RPL（SPS 索引或 PH 显式）
  推导每个 AU 的参考 POC，据此划分可独立解码的图像组。

### 不能单独输出的图像组（判定规则）

- 首个 IRAP/GDR 恢复点之前的 AU：没有可解码锚点。
- CRA 之后的 RASL 前导图像：可能引用前一 CVS，随机接入时必须丢弃。
- GDR 图像及其刷新区（POC < gdrPOC + recovery_poc_cnt）：必须参与解码
  但只能解码、不能输出；输出只能从恢复点开始。
- 参考 POC 落在本组起点之前的 AU：参考缺失，不能独立解码。

### 固定样例（sample.vvc）结论

1280x720、CTU 128、2x2 共 4 个 subpicture（id 10/11/12/13，各 5x3 CTB），
16 个 tile（每个 subpicture 4 个，每 slice 3 个 entry point），GOP 含
IDR、CRA+RASL、GDR（recovery_poc_cnt=2）：

- subpic 10、11：运动与环路滤波均受限，可独立抽取。
- subpic 12：`treated_as_pic=0`，帧间预测可越界，**不能**独立输出。
- subpic 13：`loop_filter_across=1`，环路滤波跨界，**不能**比特级精确抽取。
- AU 4（RASL）：CRA 的前导图像，不能输出，抽取时丢弃。
- AU 5–6（GDR 及刷新区）：只能解码不能输出，输出从 AU 7（POC 7）开始。

### 实现范围说明

- 解析覆盖 subpicture/参考分析所需的语法子集：SPS 至 RPL 段、PPS 分区段
  （矩形 slice、每 subpicture 单 slice）、PH、slice 头至 entry point 段；
  其余工具参数段（ALF/LMCS/WP/SAO 等）按标志位为 0 处理，遇到不支持的
  布局会明确报错而不是静默误解析。
- standalone 抽取会改写 SPS（裁剪到 subpicture 尺寸、去掉 subpicture 信令）、
  PPS（no_pic_partition）与 slice 头（去掉 subpic id 与 entry point），
  slice 负载原样拼接；raw 模式保留原参数集，仅按 subpic id 过滤 slice。
- 样例码流由 `gen` 确定性生成（本环境无 VVC 编码器且不可外网下载），
  语法布局与真实码流一致，slice 负载为占位数据。
