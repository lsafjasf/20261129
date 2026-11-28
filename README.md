# 远距离移动声源证据工具

针对“高频衰减和响度下降不匹配、听起来忽远忽近”的问题，本工具把声传播拆成三个独立量，并逐帧、逐倍频程输出证据：

1. **距离衰减**：自由场球面扩散，`p(r)/p(rRef) = rRef/r`。它只产生与频率无关的幅度变化。
2. **空气吸收**：按 ISO 9613-1 计算温湿度/气压相关的 `dB/m`，每个频带单独衰减。
3. **混响比例**：Sabine 吸收面积得到临界距离，再按频带计算直射/混响能量和湿比；混响路径的空气吸收也单独计入。

输出中不存在一个跨频带的总增益。直射路径的每频带增益是“距离 × 空气”，混响能量与直射能量分开报告，最后才得到该频带的湿比。

## 模型

距离项：

```text
G_distance = rRef / max(r, rRef)
L_distance = 20 log10(G_distance)
```

空气项（ISO 9613-1）：

```text
alpha(f) = 8.686 f^2 [ thermal + relaxation(f) ]   dB/m
L_air(f, r) = alpha(f) * r
G_air(f, r) = 10^(-L_air/20)
```

直射路径：

```text
G_direct(f, r) = G_distance * G_air(f, r)
E_direct(f, r) = G_direct^2
```

混响项（Sabine）：

```text
A = 0.161 * V / RT60
r_c = sqrt(A / (16*pi))
E_reverb(f) = (1/r_c^2) * G_air(f, reverb_path)^2
wet_ratio(f, r) = E_reverb / (E_direct + E_reverb)
```

移动源使用到达时刻反解发射时刻：

```text
t_emit = t_arrival - distance(source(t_emit), listener) / c
```

因此传播时延、发射位置、距离和所有频带证据都对应同一到达时刻。

## 使用

```bash
go run ./cmd/spatial-evidence \
  -config examples/moving-source.json \
  -format json \
  -out evidence.json
```

CSV 是“帧 × 频带”的扁平表，适合直接画频率-时间图：

```bash
go run ./cmd/spatial-evidence \
  -config examples/moving-source.json \
  -format csv \
  -out evidence.csv
```

默认输出到 stdout。仅使用 Go 标准库，无第三方依赖。

## 场景配置

`examples/moving-source.json` 是一条 40 秒内从远处经过监听者的路径，采样区间为 10–30 秒、步长 0.25 秒。

| 字段 | 含义 |
| --- | --- |
| `listener` | 监听者位置，米 |
| `reference_distance_m` | 距离衰减参考距离，默认 1 米 |
| `environment` | 温度 °C、相对湿度 %、气压 kPa |
| `reverb` | 房间体积、RT60、混响平均空气路径 |
| `bands_hz` | 倍频程中心频率；省略时使用 63–16000 Hz |
| `trajectory` | 源位置关键点，按时间线性插值，轨迹外夹紧端点 |
| `sample` | 到达时间网格：起点、终点、步长 |

## 证据字段

每个 `frames[]` 元素包含：

- `arrival_time_sec`、`emission_time_sec`、`propagation_delay_ms`
- `source_position`、`distance_m`、`speed_of_sound_mps`
- `distance_pressure_gain`、`distance_energy_gain`、`distance_attenuation_db`
- `bands[]`：每个频带的三项分解

每个 `bands[]` 元素包含：

| 字段 | 含义 |
| --- | --- |
| `frequency_hz` | 频带中心频率 |
| `air_absorption_db_per_m` | 当前气象条件下的 ISO 9613-1 系数 |
| `air_absorption_db` | 当前距离累计空气损失 |
| `air_pressure_gain` | 空气损失的幅度增益 |
| `direct_pressure_gain` | 距离与空气组合后的直射幅度增益 |
| `direct_energy` | 直射能量 |
| `reverb_path_air_db` | 混响平均路径上的空气损失 |
| `reverb_energy` | 混响能量 |
| `reverb_pressure_gain` | 混响幅度增益 |
| `wet_ratio`、`dry_ratio` | 该频带混响/直射能量占比 |
| `band_energy` | `direct_energy + reverb_energy`，仍按频带 |

CSV 额外把距离、传播时延和源坐标展开到每一行，便于按时间作图。

## 示例证据

示例场景中：

| 到达时刻 | 距离 | 16 kHz 空气损失 | 63 Hz 空气损失 | 1 kHz 湿比 |
| --- | --- | --- | --- | --- |
| 10.0 s（远） | 1845 m | 81.68 dB | 3.32 dB | 0.999998 |
| 20.0 s（近） | 5.3 m | 0.24 dB | 0.01 dB | 0.6412 |

远帧的 63 Hz 直射增益约为 `3.70e-4`，16 kHz 直射增益约为 `4.47e-8`；两者相差约 78 dB。距离项在所有频带相同，差异全部来自空气吸收，混响湿比则另由距离和房间参数决定。这能直接定位“响度下降”和“高频衰减”是否由同一个错误的总增益造成。

## 验证

```bash
go test ./...
go vet ./...
```

测试覆盖 ISO 9613-1 参考值、频率单调性、距离反平方、传播时延、逐帧频带数量、混响临界距离以及“直射增益不能跨频带共用”的约束。
