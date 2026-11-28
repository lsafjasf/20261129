# FOA 球谐旋转与逐方向核对

一阶 Ambisonics（4 通道）球谐旋转的零依赖 Python 实现，重点解决
“头部旋转后左右方向反转、仰角处理正确”的问题，并逐方向核对旋转前后
的方向与能量守恒。

## 约定（左右反转 bug 的三个常见来源）

- 坐标手性：模块内部统一使用右手系 `+x = 前，+y = 左，+z = 上`，
  `x × y = z`。若外部姿态数据使用 `+y = 右`，用
  `flip_to_y_right()` 做共轭变换后再接入。
- 角度符号：方位角 `az`、仰角 `el` 均为角度制，
  `u = (cos el cos az, cos el sin az, sin el)`，`az > 0` 指向左侧。
  旋转矩阵为主动的右手定则旋转。
- 通道顺序：ACN/SN3D（AmbiX）为 `[W, Y, Z, X]`（即分量顺序
  `[y, z, x]`，增益均为 1）；FuMa 为 `[W, X, Y, Z]`，X/Y/Z 带
  `sqrt(1/2)` 增益。两种顺序分别由 `build_acn_matrix` 与
  `build_fuma_matrix` 处理，FuMa 的缩放因子在矩阵块两侧抵消。

## 旋转与头部跟踪

W 是 0 阶通道，在任何旋转下保持不变；方向部分与笛卡尔向量同构。
头部旋转矩阵为 `H` 时，固定世界声场必须按逆矩阵 `R = H^T`
（正交即转置）反旋转。漏掉这个逆、直接用 `Rz(+yaw)` 就是报告的
故障：偏航符号反了导致左右镜像，而纯偏航不触碰 z，所以仰角仍然正确。
`buggy_head_yaw_acn_matrix()` 复现该故障。

## 运行

```sh
python3 verify_directions.py
python3 -m unittest discover -s tests -v
```

`verify_directions.py` 在方位角 -180..180、仰角 -60..60 的网格上
对 ACN 与 FuMa 同时核对解码方向、左右/仰角符号，并输出旋转前后的
相对能量误差 `|E_after - E_before| / E_before`。当前结果：

- 最大方向角误差：约 `3e-14` 度（浮点噪声量级）
- 最大相对能量误差：约 `1.5e-16`
- 方向/符号失败数：0

## 文件

- `ambisonics/rotation.py`：约定说明、旋转原语、ACN/FuMa 矩阵构造、
  编解码、能量度量、故障矩阵与 `+y=right` 适配。
- `tests/test_rotation.py`：15 个 `unittest` 用例，覆盖角度约定、
  通道顺序、单轴/组合旋转、正交性、网格能量守恒与故障复现。
- `verify_directions.py`：可执行的逐方向核对与故障演示脚本。
