# VVC 参数集激活时间线分析器

该工具只解析 VVC/H.266 的高层语法，不进行 CTU、预测、变换或像素解码。它按访问单元（AU）解析 PH/SH 的实际选择，建立 PPS、SPS、APS 的激活区间和依赖边，并标出：

- 在当前 AU 尚不存在、定义落在后续 AU 的参数集引用（`future_parameter_set`）。
- 全片均未定义的参数集引用（`missing_parameter_set`）。
- 没有可用 PH 或切片头无法解析的 AU。
- 每个参数集实例的激活区间 `[startAU, endAUExclusive)`。

## 激活规则

解析器不再把文件头中的某一组参数套到全片，而是逐个 AU 解析：

1. PH 中的 `ph_pic_parameter_set_id` 选择 PPS。
2. 被选择 PPS 的 `pps_seq_parameter_set_id` 选择 SPS，形成 `PH -> PPS -> SPS` 依赖。
3. PH/SH 中的 ALF、LMCS、scaling-list 引用选择 `APS(type, id)`。
4. 参数集按 `(kind, layer, id, APS type)` 作为键，解析到 AU 内该引用位置之前最近的定义。
5. 同一 AU 中参数集必须先于 PH/SH；若定义在同一 AU 的后面，仍算未来引用。
6. 每个参数集的激活 AU 去重后按连续区间合并；再次切换到旧 PPS/SPS 会形成新的区间。

同 ID 参数集可以重复定义。引用总是绑定到当时可见的具体实例，因此 SPS/PPS 重新定义不会被文件头实例覆盖。

## 命令行

```bash
go run ./cmd/vvc-activation -json stream.266
go run ./cmd/vvc-activation -format length-prefixed stream.bin
cat stream.266 | go run ./cmd/vvc-activation -
```

默认输入格式为 `auto`，支持 Annex B 起始码和 4 字节大端长度前缀。文本输出示例：

```text
VVC parameter-set timeline: 5 AU(s), 4 parameter set(s), 1 violation(s)
AU 0: PPS#0 SPS#0
AU 1: PPS#0 SPS#0 [before activation]
...
PPS#0@L0 from AU0 active [0,2),[4,5)
! AU1 NAL7 future_parameter_set: AU 1 references PPS#1@L0 before its definition at AU2
```

## Go API

```go
package main

import (
	"fmt"
	"os"

	"vvcact"
)

func main() {
	data, err := os.ReadFile("stream.266")
	if err != nil {
		panic(err)
	}
	report, err := vvcact.Analyze(data)
	if err != nil {
		panic(err)
	}
	fmt.Print(report)
}
```

结构化结果包含：

- `accessUnits`：每个 AU 选择的 PPS/SPS/APS、是否早于激活、违规索引。
- `parameterSets`：每个参数集实例的定义位置和激活区间。
- `references`：`PH -> PPS`、`PPS -> SPS`、`PH/SH -> APS` 依赖、具体实例和解析结果。
- `violations`：未来引用、缺失参数集、缺失 PH、头语法错误。

## 解析范围

实现覆盖激活分析需要的 SPS/PPS/PH/SH 前缀字段，包括：

- SPS 到 ALF/LMCS/显式缩放列表和虚拟边界标志。
- PPS 的 ID、切片/瓦片布局、工具信息和 `*_info_in_ph_flag`。
- 分离 PH 和嵌入切片头的 PH。
- PH/SH 中的 ALF/LMCS/scaling-list APS ID。
- 参数集引用不依赖完整参考图像列表内容和实际像素解码。

`jq` 可直接查询区间：

```bash
go run ./cmd/vvc-activation -json stream.266 |
  jq '.parameterSets[] | {key, activationIntervals}'
```
