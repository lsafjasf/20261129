# AV1 film grain 保留与重封装校验

这是一个只用 Go 标准库实现的 AV1 OBU 解析、诊断与受限修复工具。它针对以下故障：

- AV1 短片重新封装后仍可播放，但 film grain 消失；
- 解码画面出现色带（grain 合成层被移除后，量化/去块后的平坦区域更明显）；
- 目标文件里 `film_grain_params_present` 被关掉，或 frame header 的 grain 参数被省略、贴到了相邻帧。

关闭 film grain 不是兼容性修复。本工具保留（或从源流恢复）`film_grain_params()`，不会提供“关闭 grain 后视为通过”的选项。

## 语法定位

顺序如下：

1. `sequence_header_obu` 末尾：
   `film_grain_params_present`。它为 0 时，整个 sequence 中不可能出现 frame-level grain 语法。
2. `uncompressed_header()` 中，在 `reduced_txtp_set` 和 global motion 参数之后：
   ```text
   if (film_grain_params_present &&
       (show_frame || showable_frame)) {
     apply_grain                         f(1)
     if (apply_grain) {
       grain_seed                        f(16)
       update_grain                      f(1)  # INTER_FRAME 才读取
       if (!update_grain)
         film_grain_params_ref_idx       f(3)
       else
         full film_grain_params()
     }
   }
   ```
3. `update_grain=0` 时，当前帧从 `film_grain_params_ref_idx` 对应的参考帧复制参数，只替换 `grain_seed`。该索引必须属于当前帧的 `ref_frame_idx[0..6]`。
4. `show_existing_frame=1` 不重复写 grain 语法，而是继承 `existing_frame_idx` 所指帧的 film grain。

因此，“参数存在”不等于“参数绑定正确”。必须按**显示帧**核对最终生效的 seed、scaling points、AR coefficients 和引用帧。`compare` 会在目标参数等于源流前一帧/后一帧时标记 `likely_bound_to=previous_source_frame|next_source_frame`。

## 命令

```bash
# 逐显示帧查看 grain、seed、update_grain 与参数来源
go run ./cmd/av1grain inspect testdata/grain.ivf
go run ./cmd/av1grain inspect -json testdata/grain.ivf

# 比较源流与重封装产物；发现 grain 丢失/错帧/改 tile 时退出码为 1
go run ./cmd/av1grain compare testdata/grain.ivf testdata/grain-stripped.ivf

# 也可直接比较 MP4（按 stsz/stsc/stco 原样取 sample，不解码）
go run ./cmd/av1grain compare testdata/grain.ivf testdata/grain.mp4

# 仅当所有 tile 载荷逐字节一致时，从源流把 grain 语法写回目标 frame header
go run ./cmd/av1grain repair \
  -o /tmp/repaired.ivf testdata/grain.ivf testdata/grain-stripped.ivf
```

`repair` 不重新编码，输出 IVF 或裸 OBU。它会：

- 打开目标 sequence header 的 `film_grain_params_present`；
- 用源流的 `film_grain_params()` 位区间替换目标 frame header 中对应区间；
- 重算 OBU size 和 IVF frame size；
- 重新解析输出并与源流比较 grain；同时确认每个 tile payload 仍与目标/源逐字节一致。

如果目标发生过重编码、参考帧布局变化、显示属性变化，或任何 tile 字节不同，`repair` 会拒绝写文件。

## 载荷变化范围

`compare` 的 `payload` 段会报告：

- 每帧 header 起止 bit 数、grain 参数 bit 数、header bit 差；
- OBU payload 和 IVF sample 的最大字节差；
- 每帧 tile payload 是否逐字节相同；
- 同长 payload 的首个/最后一个变化字节；tile 变化时另给 tile 内变化范围。

对仓库中的故障样本：

```text
grain: displays=10 source_with_grain=10 target_with_grain=0 lost=10 mismatched=0
payload: frames=10 tiles_checked=10 tiles_unchanged=10
         max_header_bit_delta=1115 max_obu_payload_byte_delta=140
```

这说明目标文件把 10 个显示帧的 grain 都删掉了，但 10 个 tile payload 都未改变。`repair` 后 10/10 个显示帧的 grain/seed 恢复，tile 仍为 10/10 未改变。用 FFmpeg 解码源文件与修复文件，YUV 输出 SHA-256 相同。

## 输入格式

- `inspect` / `compare`：IVF（`DKIF` + `AV01`）、非分片 MP4（`av01` + `stsz/stsc/stco/co64`）、裸 AV1 low-overhead OBU 流；
- `repair`：IVF 或裸 OBU。

MP4 路径只读取 sample table 并原样取出 AV1 sample，不调用外部进程。分片 MP4（`moof/trun`）和 WebM 容器暂不解析；可先原样抽出 AV1 sample，不能解包重编码。

## 验证

```bash
go test ./...
go vet ./...
```

测试覆盖：

- 真实 libaom 带 grain 流的 sequence/frame header 解析；
- `show_existing_frame` 和 `update_grain=0` 的 grain 继承/引用绑定；
- grain 被删除后的丢失诊断与 header/tile 变化范围；
- 参数被贴到相邻帧的错帧诊断；
- MP4 sample table 抽包与 IVF/MP4 载荷对拍；
- metadata-only repair 和 tile 变化/容器变化时拒绝 repair。

测试流由 libaom 的 `film-grain-test` 生成：

```bash
ffmpeg -f lavfi -i "testsrc2=size=64x64:rate=10:duration=1" \
  -c:v libaom-av1 -cpu-used 8 -crf 40 -b:v 0 \
  -aom-params film-grain-test=4 -f ivf testdata/grain.ivf
```
