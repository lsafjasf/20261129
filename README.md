# ATSC PSIP / PAT / PMT 节目引用图

这是一个只用 Go 标准库实现的 MPEG-TS 诊断工具。它直接解析抓包中的 PAT、PMT、TVCT 和 CVCT，把以下三类关系放进同一张引用图：

- 节目号：VCT 的 `program_number`、PAT 的 program number、PMT 的 `program_number`
- 源 ID：VCT 的 `source_id` 及其对应节目
- 音频语言：VCT `service_location_descriptor` 与 PMT ES 循环中的 ISO 639 / AC-3 / E-AC-3 语言

工具会区分当前表、被替换的旧表和尚未生效的 next 表，并报告节目号错位、PMT 路由错误、语言音轨错配以及旧版本重播。

## 构建与运行

```bash
go run ./cmd/psipmap capture.ts
go run ./cmd/psipmap -json capture.ts
cat capture.ts | go run ./cmd/psipmap -
go run ./cmd/psipmap -fail-on-error capture.ts
```

输入支持 188 字节 MPEG-TS，以及常见的 192 字节 M2TS、204/208 字节 TS 封装。PSI section 会跨包组装，默认校验 MPEG-2 CRC-32。损坏样本可用 `-ignore-crc` 强制分析，但报告会保留诊断。

## 输出

报告分为：

- `Tables`：每个表实例的 PID、table ID、版本、section 范围、重复次数和状态。
- `Programs`：节目号关联的 VCT 频道、PAT 路由和 PMT 声明。
- `Sources`：`source_id` 到节目号、频道号的映射。
- `Audio language references`：每条来自 PMT 或 VCT SLS 的音频 PID、stream_type 和语言。
- `Edges`：`program -> source`、`program -> audio`、`source -> audio`、`program -> PMT PID` 等引用边。
- `Conflicts`：带严重级别和来源表的冲突。
- `Table transitions`：旧表版本到更新表版本的内容差异；若旧表在更新后仍出现，会标记 `stale`。

表状态定义：

| 状态 | 含义 |
| --- | --- |
| `current` | 该表身份下最新、完整、`current_next_indicator=1` 的版本 |
| `superseded` | 已被更新版本替换的旧当前表 |
| `next` | `current_next_indicator=0` 的预发布表，不进入当前图 |
| `incomplete` | 缺少 section，未进入当前图 |

版本号按 5 位模 32 处理。`31 -> 0` 会识别为正常回绕；更新表先出现、旧版本稍后重播时，旧版本不会被误选为当前表。

## 主要冲突

| 类型 | 级别 | 说明 |
| --- | --- | --- |
| `pmt_program_mismatch` | error | PAT 将节目 A 路由到 PMT PID，但该 PMT 声明节目 B |
| `psip_program_not_in_pat` | error | 本地 VCT 使用的节目号不在当前 PAT |
| `pat_program_not_in_vct` | warning | PAT/PMT 有节目，但当前本地 VCT 没有对应频道 |
| `pmt_missing` | error | PAT 指向的 PMT PID 没有完整当前 PMT |
| `pmt_not_routed` | warning | 观察到 PMT，但当前 PAT 没有把该 PID 路由到任何节目 |
| `audio_language_mismatch` | error | 同一 SLS/PMT 音频 PID 的语言码不一致 |
| `audio_component_missing_in_pmt` | error | SLS 声明了音频 PID，但 PMT 没有该音频组件 |
| `audio_component_missing_in_psip` | error | PMT 有音频组件，但 SLS 没有对应 PID |
| `stream_type_mismatch` | error | 同一 PID 在 SLS 与 PMT 的 stream_type 不同 |
| `program_number_collision` | error | 多个本地虚拟频道声明同一节目号 |
| `source_id_reused` | warning | `source_id` 被多个频道共享；可能是合法的 NVOD/时移组，需人工确认 |
| `stale_table_repeated` | warning | 旧表在更新版本开始后仍被观察到 |

音频比较按 PID 对齐。PMT 会读取 descriptor `0x0A`（ISO 639）、`0x81`（AC-3）和 `0xCC`（E-AC-3）；VCT 会读取 `0xA1` 服务位置描述符。未指定语言统一视为 `none`，因此 `000` 与缺少语言描述符会按规范语义处理，而不是字符串比较。

本地频道判定要求 `channel_TSID == transport_stream_id`。模拟频道（service type `0x01`）、inactive 频道（program number `0`）和 `0xFFFF` 不参与 PAT/PMT 冲突。CVCT 缺少 SLS 是允许的；TVCT 活动频道缺少 SLS 会给出警告。

## Go API

```go
package main

import (
	"fmt"
	"os"

	"psipmap"
)

func main() {
	data, err := os.ReadFile("capture.ts")
	if err != nil {
		panic(err)
	}
	report, err := psipmap.Analyze(data, psipmap.Options{})
	if err != nil {
		panic(err)
	}
	for _, conflict := range report.Conflicts {
		fmt.Printf("[%s] %s: %s\n", conflict.Severity, conflict.Kind, conflict.Message)
	}
}
```

也可使用流式入口 `psipmap.AnalyzeTransportStream(io.Reader, Options)`。结构化报告可直接用 `WriteJSON` 输出，或用 `WriteText` 生成 CLI 文本格式。

## 解析范围

- PAT：program number 到 PMT PID 的完整映射。
- PMT：program number、PCR PID、程序与 ES descriptor、音频语言。
- TVCT/CVCT：`transport_stream_id`、版本、频道号、`program_number`、`source_id`、服务类型、频道名、SLS。
- 多 section 表按版本聚合；重复 section 合并并记录重复次数。
- 适配字段、pointer_field、跨包 section、连续 section 以及 188/192/204/208 字节封装。

MGT、EIT/ETT 和加密载荷不参与当前分析；加密 TS 包会跳过并记录诊断。音频语言冲突只针对当前完整表，旧版本差异通过 `Transitions` 单独展示。

## 验证

```bash
go test ./...
go vet ./...
```

测试使用合成的 MPEG-TS 覆盖：

- 正常节目号、source ID、SLS/PMT 语言一致；
- SLS 与 PMT 语言错配和 stream_type 错配；
- PAT/PMT/VCT 节目号不一致；
- 旧表重复、更新表先到旧表后到、版本号 `31 -> 0` 回绕；
- 多 section VCT 和 M2TS 192 字节封装；
- AC-3 descriptor 语言提取。
