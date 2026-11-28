# 20261129

Repository initialized for 20261129.

## admrender/dedup — ADM 对象与 bed 的去重与能量上限

解决的问题：ADM 对象与离散 bed 覆盖相同方向时，渲染后中心能量翻倍。

### 规则

1. **去重（`dedup`）**：object × bed 跨类型对，方向角距 ≤ 容差（默认 5°）
   且时间区间相交时，只保留一路。默认保留对象（携带精确位置元数据），
   可通过 `Rules.PreferBed` 改为保留 bed。
2. **时间不相交不去重（`coexist-time-disjoint`）**：位置重叠但时间区间
   （半开 `[Start, End)`）不相交的事件不会同时发声，两路都保留。
3. **能量上限（`energy-cap`）**：同方向簇（单链接聚类）内任意时刻的
   同时能量总和超过 `Rules.EnergyCap`（默认 1.0）时，簇内所有声源统一
   乘以压缩系数，保持相对平衡、只降整体响度。
4. **可审计**：每次裁决都生成 `Decision`，`Reason` 字段解释选择依据。

### 使用

```sh
go test ./dedup/      # 运行规则测试
go run ./cmd/admdedup # 演示三种场景
```
