# dvdifo

小型 Go 库与 CLI，用 IFO 导航表解析 DVD-Video 的章节、程序链（PGC）和 cell
地址。重点处理旧盘上常见的两类问题：

- IFO 的 PTT 章节表只提供 `PGCN/PGN`，不能拿章节时间当作 VOB sector 直接 seek。
- 多角度 PGC 的角度 cell 连续存放；章节起点必须从角度块首个 cell 按角度偏移，
  但章节时间只能累计一次，不能把其余角度 cell 的时长重复相加。

实现只读取 VTS IFO，不依赖体积很大的 VOB。章节 seek 以 IFO 的 program map 和
cell playback 表为准，不把 VOB 导航包（PCI/DSI）的地址反推成章节表。

## CLI

```bash
# 列出标题 1 的所有章节（angle 1）
go run ./cmd/dvdifo -title 1 testdata/angle.ifo

# 解析第 2 章、角度 2 的真实起始 cell / VOB sector
go run ./cmd/dvdifo -title 1 -chapter 2 -angle 2 testdata/angle.ifo
```

输出为 JSON。`start_time` 是章节在规范（angle 1）时间线上的位置，单位为
90 kHz ticks；`vob.first_sector` 和 `vob.last_sector` 是 VOB sector，两者
类型和含义完全独立。

```json
{
  "chapter": {
    "chapter": 2,
    "angle": 2,
    "canonical_cell": 2,
    "cell": 3,
    "start_time": { "ticks": 900000, "time": "00:00:10.000" },
    "vob": {
      "vob_id": 1,
      "cell_id": 3,
      "first_sector": 500,
      "last_sector": 599
    }
  }
}
```

## Go API

```go
ifo, err := dvdifo.Open("VTS_01_0.IFO")
if err != nil {
    log.Fatal(err)
}

target, err := ifo.ResolveChapter(1, 2, 2) // title, chapter, angle
if err != nil {
    log.Fatal(err)
}
fmt.Println(target.StartTime, target.VOB.FirstSector)
```

主要类型：

- `Duration`：90 kHz DVD 播放时间，不是文件偏移。
- `VOBSector` / `VideoObject`：VOB 逻辑 sector 与 `VOBID/cell_id` 地址。
- `ProgramChain` / `Program` / `Cell`：PGC 程序映射和 cell playback/position。
- `ChapterTarget`：PTT 章节解析后的时间、规范 cell 和实际角度 cell。

## 小型 fixture

`testdata/angle.json` 是可读的结构化描述，`internal/testfixture` 将它编码成
真实 IFO 表布局：

| 章节 | PGN | 起始 cell | 时间线 | angle 1 sector | angle 2 sector |
| --- | --- | --- | --- | --- | --- |
| 1 | 1 | 1 | 0s | 100 | 同 angle 1 |
| 2 | 2 | 2 | 10s | 300 | 500 |
| 3 | 3 | 4 | 30s | 700 | 同 angle 1 |

第 2 章是两角度块（cell 2/3）。第 3 章的时间是 `10s + 20s`，不是把两个角度
cell 都相加得到的 `50s`。`testdata/angle.ifo` 仅 8 KiB。

重新生成并验证：

```bash
go generate ./...
go test ./...
```

## 范围

解析器面向 `VTS_xx_0.IFO` 的 title domain 子集：VTSI_MAT 指针、VTS_PTT_SRPT、
VTS_PGCIT、program map、cell playback 和 cell position。菜单 PGC、命令表、
解密、MPEG 解复用以及 VOB PCI/DSI 导航包不在范围内。
