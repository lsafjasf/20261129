# 动态点云帧间空间匹配

面向相邻帧顶点数量和顺序都变化的动态点云，不依赖顶点索引，而使用空间网格建立帧间一对一对应，并检测：

- `stable`：在稳定匹配半径内的对应点。
- `teleport`：超过瞬移阈值、但仍在瞬移搜索半径内的可疑对应点。
- `appeared`：当前帧未匹配到上一帧的新点。
- `disappeared`：上一帧未匹配到当前帧的消失点。

## 构建与运行

```bash
go build ./cmd/pcmatch
./pcmatch -out out previous.ply current.ply
```

也支持带 `x,y,z` 表头的 CSV；没有表头时默认前三列为 `x,y,z`。PLY 当前读取 ASCII 顶点属性。

常用参数：

```bash
./pcmatch \
  -voxel-size 0.05 \
  -match-radius 0.08 \
  -teleport-threshold 0.25 \
  -teleport-radius 0.50 \
  -sample-size 5000 \
  -sample-seed 20261129 \
  -heatmap-cell 0.10 \
  previous.csv current.csv
```

`-sample-size 0` 表示全量处理。默认采样使用固定随机种子、FNV-1a 哈希和空间体素分层，不依赖输入行顺序；固定参数和固定输入会得到相同结果。

## 输出

输出目录包含：

- `matches.csv`：一对一对应、原始位移、局部运动补偿后的重投影残差。
- `events.csv`：新增、消失和瞬移事件，`pair_hint` 对瞬移事件给出对应上一帧索引。
- `reprojection_error_grid.csv`：按当前帧 XY 空间网格聚合的平均/最大重投影误差。
- `reprojection_error.png`：对应误差网格的热力图。
- `summary.json`：参数、采样规模、完整结果和统计摘要。

## 算法

1. 对两帧分别做确定性空间体素采样，保留原始索引。
2. 以上一帧建立 3D 空间哈希网格，只搜索相邻体素内的候选点。
3. 按欧氏距离、双端索引排序候选对，贪心消费候选以保证一对一。
4. 先匹配稳定点，再在剩余点中检测瞬移点；未匹配点记为新增或消失。
5. 用稳定对应在体素内估计平均局部运动，预测当前点位置。
6. 计算预测点和实际当前点的 3D 残差，将平均残差聚合到当前帧 XY 网格并绘制热力图。

局部运动场用于吸收人体连贯运动，残差更高的网格表示局部对应不可靠、补帧轮廓容易抖动。参数应按点云坐标单位标定：如果坐标单位是米，默认值代表 5 cm 体素、8 cm 稳定匹配半径和 25 cm 瞬移阈值。

## 测试

```bash
go test ./...
go vet ./...
```
