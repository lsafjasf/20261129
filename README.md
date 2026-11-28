# 小型相机阵列相对标定

外部标定文件丢失时，从各机位共同可见的标记观测恢复相机相对位姿、三维标记和尺度。实现只使用 Go 标准库。

## 能力

- 已知标记三维坐标：单机位 PnP（平面用单应/IPPE，多解全部保留；非共面用 PnP-DLT 初始化）加鲁棒重投影精化。
- 只有共同可见标记 ID 和像素坐标：8 点本质矩阵初始化、四解 cheirality 选择、三角化、增量 PnP 注册和再次三角化。
- 尺度：支持可见标记间实测距离或 `meters_per_unit`。没有米制基准时明确输出 `scale.status = "relative"`，不会把归一化重建伪装成米。
- 歧义：保留所有近等残差候选，分类 `sign`、`mirror`、`repeated_symmetry`，并参考检测器的 `mirrored`、符号极性、重复符号和标记布局自同构。
- 人工项：每个输入相机始终有结果条目。无法唯一标定的相机标记为 `manual_review`，同时进入 `manual_queue`，不会静默选一个候选丢弃。

## 构建与运行

```bash
go build ./cmd/volcal
./volcal -in calibration.json -out result.json
```

仓库内附带可直接运行的已知标记布局样例：

```bash
go run ./cmd/volcal -in examples/known_layout.json -out result.json
```

只有 2D 标记观测、没有标记三维坐标的多视图样例：

```bash
go run ./cmd/volcal -in examples/relative_only.json -out result.json
```

从标准输入读取并做严格模式（存在人工项返回退出码 2）：

```bash
cat calibration.json | ./volcal -in - -out - -fail-on-manual
```

也可以直接调用库：

```go
result, err := volcal.Solve(problem)
result, err = volcal.SolveJSON(data)
```

## 坐标约定

- 世界/标记坐标右手系。
- 相机坐标遵循视觉惯例：`+X` 向右、`+Y` 向下、`+Z` 向前。
- `pose.rotation_quaternion` 和 `pose.center` 表示 **camera-to-world**：

```text
X_world = R_camera_to_world * X_camera + center
```

- 像素投影为 `u = fx*x/z + cx`、`v = fy*y/z + cy`。
- `relative_to_reference.rotation_quaternion` 与 `translation` 表示 **reference-to-camera**：

```text
X_camera = R * X_reference + t
```

这样下游可直接把参考机位坐标系中的点变换到当前机位。

## 输入

```json
{
  "reference_camera": "cam0",
  "markers": [
    {"id": "M0", "symbol": "A7", "position": [0, 0, 0], "symmetry": 1},
    {"id": "M1", "symbol": "B2", "position": [0.2, 0, 0]}
  ],
  "cameras": [
    {
      "id": "cam0",
      "width": 1920,
      "height": 1080,
      "intrinsics": {"fx": 1500, "fy": 1500, "cx": 960, "cy": 540},
      "observations": [
        {"marker": "M0", "u": 810.2, "v": 532.7, "confidence": 0.98,
         "mirrored": false, "symbol": "A7"}
      ]
    }
  ],
  "scale": {
    "type": "marker_distance",
    "marker_a": "M0",
    "marker_b": "M1",
    "meters": 0.25
  },
  "options": {
    "reprojection_tolerance_px": 3.0,
    "ambiguity_error_ratio": 1.35
  }
}
```

### 两种标记模式

- `markers[].position` 至少给一个值时，走已知标记坐标模式。未提供坐标的标记观测不参与该机位求解；可用观测不足的机位进入人工队列。
- 所有标记都没有 `position` 时，走多视图模式。要求至少一对相机共享 8 个以上标记；其余机位通过已重建标记增量注册。

`width`/`height` 用于默认主点。内参也可用水平视场角：

```json
{"horizontal_fov_deg": 62}
```

缺少焦距且没有视场角时，该相机保留为人工项，不会猜测内参。

## 尺度的可观测性

仅凭图像，相机平移和场景深度只能恢复到全局尺度。工具因此区分：

- `marker_distance`：用两个标记的重建距离与实测米数求比例，缩放所有相机中心、相对平移和重建标记。
- `meters_per_unit`：输入坐标单位到米的已知比例。
- 无 `scale` 或 `type: "none"`：输出 `status: "relative"`、`gauge: "marker_units"` 或 `"reconstruction_units"`，相机间距离仍一致，但不是米制。
- 指定米制但参考标记无三维位置：`status: "unresolved"` 并在 `manual_queue` 中保留 `subject: "scale"`。

## 歧义与人工项

每个候选都保留 `pose`、`rms_px`、`inlier_count`、`positive_depth_count` 和 `source`。主要规则：

- `sign`：候选具有可比重投影误差但深度/符号方向不一致；包括本质矩阵分解的 cheirality 支持接近，以及低视差初始化。
- `mirror`：两个有效候选位于标记平面两侧且误差接近；检测器报告 `mirrored: true` 也直接阻止自动确认。
- `repeated_symmetry`：重复符号、同一帧重复 ID、标记自身旋转对称，或可见标记布局存在非恒等刚体/镜像自同构。符号唯一时布局对称只记录为非阻塞信息；符号为空或重复时阻塞。
- 其它阻塞项：观测不足、无合理位姿、内参缺失、输入标记引用错误。

一旦存在阻塞歧义，`status` 为 `manual_review`。最佳候选仍放在 `pose` 中作为提议值，全部候选放在 `candidates` 中，人工项包含 `candidates` ID 和处理建议。

## 输出摘要

```json
{
  "cameras": [{
    "id": "cam0",
    "status": "calibrated",
    "pose": {"rotation_quaternion": [1,0,0,0], "center": [0,0,0]},
    "relative_to_reference": {"reference_camera": "cam0",
      "rotation_quaternion": [1,0,0,0], "translation": [0,0,0]},
    "rms_px": 0.42,
    "candidates": [],
    "ambiguities": []
  }],
  "manual_queue": [],
  "scale": {"status": "resolved", "gauge": "meters"},
  "summary": {"camera_count": 8, "calibrated": 8, "manual_review": 0}
}
```

多视图模式还会输出 `reconstructed_markers`，其 `views` 是参与三角化的已注册机位数。

## 验证

```bash
go test ./...
go vet ./...
```

测试覆盖：平面/非共面 PnP、本质矩阵四解与 cheirality、多机位增量重建、相对旋转、米制尺度、镜像/符号证据、重复对称布局、观测不足时相机不丢失。

## 边界

- 少于 8 个共同标记的纯多视图初始化会被拒绝；这是为了保证本质矩阵稳定，不用错误位姿污染重建。
- 当前增量重建没有实现大规模全局 bundle adjustment；对小型阵列和无噪声/低噪声数据集，三角化与逐机位精化已足以给出相对位姿。生产数据可在此结果上继续做全局优化，人工项仍需人工确认。
- 平面标记接近正视时会存在结构性双解，这是几何问题而非数值错误；结果会保留候选而不是强行选边。
