# RIST 接收端恢复路径重建

模拟 RIST Simple Profile 接收端，针对“重复包、迟到包、重传成功被统计成同一种
恢复”的问题，按 **会话(SSRC)、序列号(RTP seq)、到达时间(pcap 时间戳)** 重建每个
序列号的恢复路径，并把以下处置严格区分开：

| disposition | 含义 | 计入恢复? |
| --- | --- | --- |
| `original_in_order` | 首次按序到达的可用原始包 | 否（正常流量） |
| `duplicate` | 序列号已在缓冲区中的冗余重复副本 | 旧口径算恢复，新口径单列 |
| `retrans_recovered` | 缺口在播放截止前由带 RIST 重传位的包填补 | 是（重传恢复） |
| `late_original` | 缺口在播放截止前由无重传位的迟到原始包填补 | 是（迟到恢复） |
| `unavailable` | 缺口超过播放窗口仍未填补，判定不可用 | 否（丢失） |
| `late_duplicate` | 缺口已恢复/已过期后才到的副本，无法改变结果 | 否（丢弃） |

## 协议模型（由 Go 生成、零第三方依赖）

- 经典 libpcap（小端、微秒、Ethernet 链路层），见 `internal/pcap`。
- Ethernet/IPv4/UDP，接收端固定使用 RTP 端口 5000、RTCP 端口 5001。
- RTP（PT 96）带 RFC 5285 一字节头扩展（profile `0xBEDE`），RIST 扩展 ID 1，
  其数据字节的 R 位（`0x08`）标识重传包。
- RTCP 通用 NACK（RFC 4585，PT 201 / FMT 1），每个反馈携带一个 PID。
- 序列号比较按 RFC 3550 处理 16 位回绕，见 `internal/seq`。

## 运行

```sh
go run ./cmd/capturegen           # 生成 artifacts/rist-capture.pcap
go run ./cmd/recovery             # 重建并输出 CSV 与终端汇总
go test ./...                     # 单元测试（含回绕场景）
```

`recovery` 参数：

- `-in` 输入 pcap，默认 `artifacts/rist-capture.pcap`
- `-playout-usec` 播放/丢包检测窗口，默认 `100000`（100 ms）
- `-path` 逐序列号恢复路径 CSV，默认 `artifacts/recovery-path.csv`
- `-stats` 每会话统计 CSV，默认 `artifacts/recovery-stats.csv`

## 重建算法

1. 读取全部帧并按到达时间稳定排序（pcap 本身也已按时间写入）。
2. 按目的端口分发：5001 解析 NACK 并记录 `(会话, 序列号) -> NACK 时间`；
   5000 解析 RTP。
3. 每收到一个新高水位序列号，把跳过的序列号登记为缺口并记录缺口检测时间。
4. 处理任意包前先让到期缺口转 `unavailable`（检测时间 + 播放窗口）。
5. 命中未到期缺口：带重传位 => `retrans_recovered`，否则 => `late_original`，
   并记录恢复时延；命中已结束缺口 => `late_duplicate`。
6. 低于高水位且无缺口 => `duplicate`。抓包结束仍开放的缺口在 `Flush` 时判丢失。

## 旧口径 vs 新口径

`recovery-stats.csv` 同时给出两类数字：

- `legacy_recovered_total`：旧统计，把重复、迟到、重传都算作“恢复”。
- 分列的 `duplicate / retrans_recovered / late_original / unavailable /
  late_duplicate`：新口径，互不重叠。

示例抓包中，旧口径会话 A 报告 4 次“恢复”，新口径拆成 1 次重复、2 次重传、
1 次迟到，另有 1 个真正不可用序列号和 1 个被丢弃的迟到副本，二者均不计恢复。
