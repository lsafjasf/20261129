# 光场微透镜亮度校正

本仓库用 Go 标准库实现了微透镜光场视图坐标、微透镜阵列采样映射、平场亮度校正表，以及中心/边缘视图验证。校正表是固定标定结果，不按待校正场景重新归一化。

## 快速运行

```bash
go test ./...
go run ./cmd/lfdemo -out artifacts
```

演示生成 48×48 个微透镜、每个微透镜 9×9 个视图、微透镜间距 9 px 的 432×432 原始图。合成数据包含 58% 视图边缘 vignetting、6.5% 四邻域视图串扰和读出噪声。

核心结果：

```text
uniform target: raw edge deviation 58.002% -> corrected 0.025%
view (u=+0,v=+0): gain 1.0000, mean 0.7200 -> 0.7200
view (u=-4,v=+0): gain 1.4085, mean 0.5112 -> 0.7200
view (u=-4,v=-4): gain 2.3809, mean 0.3025 -> 0.7201
two-zone contrast: true ratio 3.1200, corrected error 0.1073%, drift 2e-13%
validation: PASS
```

## 坐标与阵列

视图网格必须是奇数行列，`(column,row)=(4,4)` 是 9×9 视图中的中心视图。视图坐标同时给出：

- `u = column - centerColumn`、`v = row - centerRow`
- 归一化坐标 `s = u / centerColumn`、`t = v / centerRow`
- 相对微透镜中心的传感器偏移 `sensor_dx = u * pitchX / viewColumns`

第 `(lensColumn,lensRow)` 个微透镜中心为：

```text
centerX = originX + lensColumn * pitchX
centerY = originY + lensRow  * pitchY
```

对应视图 `(viewColumn,viewRow)` 的采样位置为：

```text
x = centerX + (viewColumn - centerColumn) * pitchX / viewColumns
y = centerY + (viewRow    - centerRow)    * pitchY / viewRows
```

`originX/originY` 默认是第一个微透镜覆盖区域的中心，即 `(pitch-1)/2`。采样使用双线性插值，因此坐标不要求始终落在整数像素上。

## 亮度校正表

设视图 `v` 的平场均值为 `M_v`，中心视图平场均值为 `M_0`，则表中：

```text
gain_v = M_0 / M_v
corrected_v(x,y) = gain_v * raw_v(x,y)
```

`brightness_table.csv` 每行包含视图行列、`u/v`、`s/t`、传感器偏移、平场均值和增益。`brightness_table.json` 同时保存微透镜阵列几何，可直接用于 `lfcal apply`。

因为同一视图所有像素乘同一个 `gain_v`，任意两点 `a,b` 的亮度比保持：

```text
(gain_v * a) / (gain_v * b) = a / b
```

代码不会根据待校正图像均值、直方图或曝光重新计算增益，所以不会抹掉真实场景的亮暗差或不同场景间的曝光差。测试 `TestFixedTableDoesNotNormalizeSceneExposure` 和 `TestContrastIsPreservedByFixedViewGain` 分别覆盖这两点。

## 真实数据

平场标定：

```bash
go run ./cmd/lfcal calibrate \
  -flat flat.png -out brightness_table.json \
  -lens-rows 48 -lens-cols 48 \
  -pitch-x 9 -pitch-y 9 \
  -view-rows 9 -view-cols 9
```

如果微透镜阵列原点不是默认值，可加 `-origin-x`、`-origin-y`。需要 CSV 时加 `-csv brightness_table.csv`。

切出并校正一个视图：

```bash
go run ./cmd/lfcal apply \
  -table brightness_table.json -raw raw.png \
  -view-col 0 -view-row 4 \
  -out left_corrected.png -raw-view left_raw.png
```

输入支持 8 位、16 位灰度 PNG 和彩色 PNG；彩色输入按 Rec.709 权重转换。输出为 16 位灰度 PNG。

## 验证产物

`go run ./cmd/lfdemo` 在 `artifacts/` 写入：

- `microlens_array.json/csv`：阵列尺寸、间距、中心及每个微透镜覆盖范围
- `view_coordinates.csv`：81 个视图的 `u/v`、`s/t` 和传感器偏移
- `brightness_table.json/csv`：81 项固定亮度增益
- `validation.json`：均匀性、中心/边缘视图、对比度保持结果
- `view_{center,left,right,top,bottom,...}_{raw,corrected}.png`：原始与校正视图
- `raw_{flat,uniform,scene}.png`：合成原始微透镜图

合成原始图中的串扰用于检验采样和校正流程；亮度表修正的是每个视图的固定光学响应。它不会做依赖场景内容的自适应处理，因此不会制造或删除真实亮度差。
