# 20261129

Blu-ray 无缝分支（seamless branching）音频切换分析器。

多个播放列表共享 clip 片段时，`branchcheck` 检查 segment 复用、入口时间
（45 kHz IN/OUT → 90 kHz PTS）与音频 preroll，定位会产生重复或截断的切换。

```sh
go test ./...
go run ./cmd/branchcheck testdata/demo_manifest.json
go run ./cmd/branchcheck --json --severity error testdata/demo_manifest.json
```

设计与诊断代码说明见 `docs/design.md`。
