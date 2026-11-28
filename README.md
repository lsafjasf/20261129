# HEVC access-unit slice reorder and dependency check

用于修复重封装后 HEVC 访问单元内 slice segment 顺序错乱的问题。典型症状是
两个 `dependent_slice_segment_flag=1` 的片段互换后，播放器在 CTU 行边界出现
半个 CTU 行花屏：dependent slice segment 继承前一个 independent slice segment
的 slice header 状态，地址却跳到了后一个片段的 CTU，导致解码起点与 CTU 行
不对齐。

程序只重排访问单元内部的 VCL NAL 占位，不移动参数集、AUD、SEI 等非 VCL NAL
所占的位置，slice payload 字节保持不变。

## 工作流程

1. 解析 Annex B 或 length-prefixed（MP4/hvcC 样本格式）NAL。
2. 解析 SPS，得到 `PicWidthInCtbsY * PicHeightInCtbsY`；解析 PPS 得到
   `dependent_slice_segments_enabled_flag`。
3. 解析每个 slice segment header 的前缀：
   `first_slice_segment_in_pic_flag`、`slice_pic_parameter_set_id`、
   `dependent_slice_segment_flag`、`slice_segment_address`。地址位宽为
   `Ceil(Log2(PicSizeInCtbsY))`。
4. 对每个访问单元按以下稳定排序键重建 VCL 顺序：
   首片段优先，其次 `slice_segment_address` 升序；地址相同时 independent
   segment 在 dependent segment 之前。
5. 对修改前、修改后的顺序分别执行依赖检查，并输出两份 NAL 顺序。

依赖检查覆盖：

- 缺少 `first_slice_segment_in_pic_flag=1`，或该片段不在访问单元首位；
- 首片段地址不是 0，或出现重复地址；
- 地址倒退，尤其是 dependent segment 跑到其依赖的 independent segment 前面；
- dependent segment 之前没有 independent segment；
- dependent segment 与它继承的 independent segment 使用不同 PPS；
- 地址超出 SPS 推导出的 `PicSizeInCtbsY`。

## 构建与使用

只依赖 Go 标准库。

```sh
go build -o hevc-au-order ./cmd/hevc-au-order

# Annex B 或 length-prefixed 输入会自动识别
./hevc-au-order -in broken.h265 -out fixed.h265

# 只检查并打印顺序，不写文件
./hevc-au-order -in broken.h265

# 明确指定格式
./hevc-au-order -in broken.h265 -format annexb
./hevc-au-order -in sample.bin -format length -length-size 4

# 仍有未解决依赖错误时返回非 0
./hevc-au-order -in broken.h265 -strict
```

也可以从 stdin 读取，例如 `cat broken.h265 | ./hevc-au-order -in -`。

示例输出：

```text
AU #0 (6 NAL units)
  before: #0 AUD | #1 SPS | #2 PPS | #3 TRAIL_R first=1 addr=0 indep pps=0 | #4 TRAIL_R first=0 addr=32 dep pps=0 | #5 TRAIL_R first=0 addr=16 dep pps=0
  after : #0 AUD | #1 SPS | #2 PPS | #3 TRAIL_R first=1 addr=0 indep pps=0 | #5 TRAIL_R first=0 addr=16 dep pps=0 | #4 TRAIL_R first=0 addr=32 dep pps=0
  reordered: yes
  dependency issues before:
    - [dependent-out-of-order] NAL #5: dependent slice segment at CTB 16 follows address 32; its inherited slice state is applied after a later slice segment

result: 1 reordered access unit(s), 0 unresolved issue(s)
```

## 作为库调用

```go
stream, err := hevcau.Analyze(data, hevcau.Options{Framing: hevcau.FramingAuto, LengthSize: 4})
if err != nil {
    log.Fatal(err)
}
fmt.Print(hevcau.FormatReport(stream))
fixed, err := stream.BytesAfter()
```

## 限制

- SPS/PPS 必须在 slice 之前出现在同一输入流中。只带 hvcC 参数集、样本数据中
  不含参数集的 MP4 片段，需要先注入参数集或另做容器级解析。
- 当前按单层 HEVC 访问单元建模；多层扩展流（如 SHVC）需要按 `nuh_layer_id`
  分层重排和校验。
- 这是头部级工具，不解码像素。它能定位顺序与依赖错误，但无法判断 slice
  payload 本身是否已经损坏。
- 输出只重建 NAL 顺序，不修改 MP4 的 sample table、时间戳或其他容器元数据。
