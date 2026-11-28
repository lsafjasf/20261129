# Blu-ray MPLS / CLPI 只读检查器

用 Go 标准库解析 Blu-ray BDMV 的 `MPLS` 播放列表，并与 `CLPI`
中的 STC segment 时间轴核对：

- PlayList / PlayItem、clip id、`stc_id`、`in_time`、`out_time`
- 主视频与主音频 STN 流（可显示两条音轨、语言和 PID）
- PlayListMark；`mark_type == 1` 视为章节
- PlayItem 的 in/out 是否落在 `stc_id` 对应 segment 的
  `presentation_start_time..presentation_end_time` 内
- 章节 mark 是否落在引用的 PlayItem 与 segment 内
- 章节按 PlayList 时间轴排序是否倒退

所有时间以 MPLS/CLPI 原生的 45 kHz tick 读取，报告中同时给出时分秒毫秒。

## 使用

```bash
go run . /path/to/BDMV
go run . /path/to/disc-root
go run . /path/to/BDMV/PLAYLIST/00001.mpls
go run . -json /path/to/BDMV
```

默认扫描当前目录。目录形式支持：

- `BDMV/PLAYLIST/*.mpls`
- 直接传入 `BDMV` 或 `PLAYLIST` 目录
- 单个 `.mpls` 文件（CLPI 从同级的 `../CLIPINF` 查找）

退出码：`0` 无错误，`1` 发现不可播放点/章节错误，`2` 参数、文件或解析失败。

## 判定口径

PlayItem 的时间区间按闭区间处理：

- `in_time >= segment.start && in_time < segment.end`
- `out_time > segment.start && out_time <= segment.end`

mark 允许等于 PlayItem/segment 的端点。章节的播放列表位置由“前面所有
PlayItem 的时长 + 本章在当前 PlayItem 内的偏移”计算。

当前检查主路径 PlayItem 及其首角度 clip，不展开 SubPath，也不读取
M2TS/EP-map 做包级校验。

程序只调用 `os.Stat`、`os.ReadDir` 和 `os.ReadFile`，不会修改 BDMV、
CLPI、MPLS 或 M2TS 文件。

## 测试

```bash
go test ./...
go vet ./...
```
