# 20261129

Repository initialized for 20261129.

## vp9seg

`vp9seg/` 是一个纯 Go 标准库实现的 VP9 segmentation 解析包：

- 解析 uncompressed frame header 中的 segmentation flags
  （`segmentation_enabled` / `update_map` / `temporal_update` /
  `update_data` / `abs_or_delta_update`）、7 个 tree probs 与 3 个
  pred probs（prediction mode），以及每个 segment 的 feature 数据
  （ALT_Q / ALT_LF / REF_FRAME / SKIP）。
- 按 `QP = clamp(base_q_idx + delta)`（delta 模式）或绝对值模式重建
  每个 8x8 块的实际量化参数（`Frame.QPMap` / `Frame.QPAt`）。
- 跨帧状态由 `Tracker` 维护：keyframe、intra-only、error-resilient
  帧或分辨率变化时，上一帧的 segmentation map 与 feature 数据会被
  判定失效，块标签回退到 segment 0，不会沿用参考关系已失效的旧映射。
- 附带 VP9 bool 算术解码器，用于从 tile 压缩数据中读取每块
  segment ID（时域预测 + segment tree）。

运行测试：`go test ./...`
