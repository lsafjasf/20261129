# viewtile

把只含矩形范围的 360 视频主清单，映射成一次 yaw / pitch / FOV 视口请求真正需要的 tile 与媒体分片。项目包含可复用的 Go 库和 `tileprobe` CLI。

主清单不需要额外写球面边界。工具根据等距柱状图的像素矩形推导经纬度边界，再用视口四角的球面多边形与 tile 的经线/纬线求交。

## 坐标约定

- 源帧为 `equirectangular`，x 向右、y 向下；tile 范围是半开区间 `[x, x+width) × [y, y+height)`。
- 经度：`lon = x / width * 360 - 180`，纬度：`lat = 90 - y / height * 180`。
- `yaw=0` 朝向源图中心，正值向右；`pitch=0` 位于赤道，正值向上。
- `hfov` / `vfov` 是完整视场角，范围为 `(0, 180)`；不支持 roll。
- CLI 省略 `-vfov` 时，按 `vfov = 2*atan(tan(hfov/2)/aspect)` 推导。

## 清单格式

时间单位为秒，segment 的有效区间为 `[start, start+duration)`。

```json
{
  "version": 1,
  "projection": "equirectangular",
  "width": 4096,
  "height": 2048,
  "duration": 20,
  "tiles": [
    {
      "id": "r0c0",
      "x": 0,
      "y": 0,
      "width": 1024,
      "height": 1024,
      "segments": [
        {"start": 0, "duration": 2, "uri": "r0c0/000.m4s"},
        {"start": 2, "duration": 2, "uri": "r0c0/001.m4s"}
      ]
    }
  ]
}
```

`version` 和 `projection` 可省略，但只支持版本 1 和等距柱状投影。

## CLI

```bash
go build -o tileprobe ./cmd/tileprobe

# 检查缺片、重叠和每块 tile 的时间线空洞
./tileprobe validate manifest.json

# 求某个视口在 2.5s 时最少需要的 tile segment
./tileprobe request manifest.json \
  -yaw=30 -pitch=10 -fov=90 -vfov=60 -time=2.5
```

路径和选项可以任意顺序。`request` 默认按 16:9 推导垂直 FOV，并输出：

```text
viewport: yaw=30.000 pitch=10.000 hfov=90.000 vfov=60.000 time=2.500
selected tiles (4): [r0c1 r0c2 r1c1 r1c2]
required segments (4):
  r0c1/1.m4s start=2.000 duration=2.000 tiles=[r0c1]
  r0c2/1.m4s start=2.000 duration=2.000 tiles=[r0c2]
  r1c1/1.m4s start=2.000 duration=2.000 tiles=[r1c1]
  r1c2/1.m4s start=2.000 duration=2.000 tiles=[r1c2]
viewport audit: coverage=100.0000% missing=0 overlap=0 samples=4225
result: OK
```

两个子命令都支持 `-json`。`validate` 在存在覆盖空洞、矩形重叠或 segment 时间线空洞时退出码为 1；`request` 在缺少当前 segment 或选中 tile 未覆盖完整视口时退出码为 1。

## 最小请求语义

`SelectRequest` 只选择球面边界与视口相交的 tile，并只取请求时刻所在的一个 segment，不拉取未来分片。不同 tile 指向相同 URI/时间范围时会合并，因此 `required segments` 中的 URI 数量可能小于 tile 数量。这是“覆盖视口所需的最小分片集合”，不是用冗余 tile 做任意集合覆盖优化。

## Go API

```go
manifest, err := viewtile.LoadManifest("manifest.json")
viewport := viewtile.Viewport{Yaw: 30, Pitch: 10, HFOV: 90, VFOV: 60}

coverage, err := viewtile.AnalyzeCoverage(manifest)
tiles, err := viewtile.VisibleTiles(manifest, viewport)
request, err := viewtile.SelectRequest(manifest, viewport, 2.5)
audit, err := viewtile.AuditViewportTiles(
    manifest, viewport, request.SelectedTiles, 65,
)
```

`AnalyzeCoverage` 按所有 tile 边界切分源图，精确报告未覆盖像素和被两个及以上 tile 覆盖的矩形。`AuditViewportTiles` 在屏幕平面采样，验证选中的 tile 是否完整覆盖视口以及是否互相重叠。

## 测试

```bash
go test ./...
```

测试完全由 Go 生成数据，不依赖预置媒体：

- 生成 6×3 tile 清单，注入矩形空洞和重叠，检查精确面积及 tile 列表。
- 生成随机 yaw/pitch/FOV，采样视口射线，确认命中 tile 全部被选择；覆盖经度接缝、日期变更线、纬线接缝和极区。
- 生成合成等距柱状帧，切成 PNG tile 帧；按视口逐像素反投影，读取选中的 tile 帧并与源帧比对。
- 端到端测试 `validate` / `request` 命令、退出码和 JSON 输出。
