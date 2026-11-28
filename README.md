# stereo360

面向立体 360 RGB-D 全景的逐眼球面重投影与视差检查。实现只依赖 Go 标准库。

核心处理流程：

1. 每个视图像素按自己的投影模型、旋转和投影中心反投影成三维点。
2. 用径向深度把点云投到公共球面 ERP 目标，并以深度缓冲解决重叠。
3. 根据两眼球心与公共目标点计算实际立体视差，区分合法的近景视差、立方体面边界错位、重投影残差和遮挡。
4. 输出正常立体、面边界错位、遮挡、去遮挡及其他诊断掩码。双眼都无样本的区域写入不可恢复掩码。

## 坐标与输入

- 世界坐标采用右手系：`+X` 向右、`+Y` 向上、`+Z` 向前。
- ERP 经度 `-pi` 对应图像左边界，纬度 `+pi/2` 对应上边界。
- 立方体面为六个标准 90 度面。每个面可配置独立 `center`、旋转和深度，因此可以准确处理面级投影中心不一致。
- 深度是沿当前视图射线到表面的**径向距离**，单位为米。`0`、负数、`NaN` 和无穷大都表示无效深度。
- 标准库不包含视频编解码器，因此输入是已解码的帧图像（PNG/JPEG）。可逐帧调用库或 CLI。

## 快速运行

直接输入左右眼 ERP RGB-D 帧：

```bash
go run ./cmd/stereo360 \
  -left left.png -left-depth left_depth.png \
  -right right.png -right-depth right_depth.png \
  -baseline 0.064 -depth-scale 0.001 \
  -out result
```

`-depth-scale 0.001` 表示 16 位深度 PNG 以毫米存储。若深度图已直接保存米，则设为 `1`。

输出目录包含：

- `left.png`、`right.png`：重投影到公共球面的左右眼。
- `labels.png`：绿色为正常立体，橙色为面边界错位，黄色为其他重投影残差，深蓝为遮挡。
- `occlusion.png`：青色表示左眼缺失，黄色表示右眼缺失，品红表示不可恢复。
- `unrecoverable.png`：双眼都没有样本的区域。
- `disocclusion.png`：遮挡洞附近存在显著深度间断的区域。
- `seams.png`：参与判定的立方体面边界带。
- `preview.png`：带遮挡和面错位标注的预览图。
- `report.json`：统计、视差范围和掩码文件列表。

## JSON 场景

JSON 既可描述左右眼 ERP，也可描述每眼六个立方体面。相对路径相对于 JSON 文件所在目录。

```json
{
  "target": {
    "width": 2048,
    "height": 1024,
    "yaw_deg": 0
  },
  "depth": {
    "scale": 0.001
  },
  "left": {
    "views": [
      {
        "name": "front",
        "image": "left/front.png",
        "depth": "left/front_depth.png",
        "projection": {"kind": "cube", "face": "+z"},
        "center": [-0.032, 0.0, 0.0]
      }
    ]
  },
  "right": {
    "views": [
      {
        "name": "front",
        "image": "right/front.png",
        "depth": "right/front_depth.png",
        "projection": {"kind": "cube", "face": "+z"},
        "center": [0.032, 0.0, 0.0]
      }
    ]
  },
  "options": {
    "seam_band_pixels": 2,
    "color_mismatch": 0.08,
    "depth_mismatch": 0.02
  },
  "output": "result"
}
```

实际立方体输入应在每只眼的 `views` 中提供 `+x`、`-x`、`+y`、`-y`、`+z`、`-z` 六个面。若省略 `target.center`，目标中心取所有视图中点的平均值。

运行：

```bash
go run ./cmd/stereo360 -config scene.json
```

## 库接口

```go
analysis, err := stereo360.InspectParallax(leftEye, rightEye, stereo360.Target{
    Width: 2048,
    Height: 1024,
    Center: stereo360.Vec3{},
}, stereo360.Options{})
```

关键结果：

- `analysis.DisparityPx`：正常立体视差的水平分量，单位为公共目标像素。
- `analysis.Labels`：逐像素 `LabelNormalStereo`、`LabelFaceSeamMisalignment`、`LabelReprojectionMismatch` 或 `LabelOccluded`。
- `analysis.SeamMask`：源样本位于立方体面边界的候选区。
- `analysis.MisalignmentMask`：面边界处存在明显光度残差且深度连续，判为面边界错位。
- `analysis.OcclusionMask`：按位标记左眼/右眼缺失、去遮挡和不可恢复区域。
- `analysis.UnrecoverableMask`：左右眼均无样本，不能用现有数据恢复。

面边界判定不会把合法的近景视差直接当作错误：先按真实视差几何估算正常视差；只有公共球面重投影后仍存在接缝残差，且该残差不能用深度轮廓解释时，才标为面边界错位。

## 验证

```bash
go test ./...
go vet ./...
```

测试覆盖 ERP/立方体投影往返、近景跨越 45 度面边界时的合法视差、接缝错位判定，以及不可恢复遮挡掩码。
