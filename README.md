# CMAF switching-set 初始化段检查

Go 实现的标准库工具，用于检查同一视频 switching set 中的表示能否无缝切换。
工具会解析每个初始化段中的 `tkhd`、`hdlr`、`mdhd`、`stsd` 和
`avcC`/`hvcC`/`vpcC`/`av1C`，并比较：

- track：`track_ID` 和 handler（例如 `vide`）
- codec：sample entry、编码族、profile、level、codec string、配置字节
- timescale：`mdhd.timescale`
- resolution：`tkhd` 显示尺寸和 sample entry 编码尺寸
- init fragment：完整字节的 SHA-256，以及首个/最后一个不同字节位置

## 构建与运行

```bash
go test ./...
go build ./cmd/cmaf-switch-check
./cmaf-switch-check -manifest switching-set.json -format text
./cmaf-switch-check -manifest switching-set.json -format json
```

退出码：`0` 表示允许无缝切换，`1` 表示存在拒绝项，`2` 表示输入/解析错误。

## 输入

```json
{
  "switchingSet": "video",
  "representations": [
    {
      "id": "high",
      "init": "init-high.mp4",
      "track": {"id": 1, "handler": "vide"},
      "codec": "avc1.640028",
      "timescale": 90000,
      "resolution": {"width": 1920, "height": 1080}
    },
    {
      "id": "main",
      "init": "init-high.mp4",
      "track": {"id": 1, "handler": "vide"},
      "codec": "avc1.4d4028",
      "timescale": 90000,
      "resolution": {"width": 1920, "height": 1080}
    }
  ]
}
```

`track`、`codec`、`timescale`、`resolution` 是可选声明值，用于和初始化段中的
实际值核对。检测“profile 不同却复用同一初始化段”时必须声明各表示的
`codec`：同一份 init 字节解析出的 profile 必然相同，仅靠文件本身无法推断
它被错误用于另一个表示。`init` 也可写成 `initFragment`。

## 判定规则

以下任一项不同都会拒绝无缝切换，并输出只包含实际差异字段的
`minimal differences`：

- `track.id` / `track.handler`
- `codec`、`codec.profile`、`codec.level`、`codec.string` 或配置哈希
- `timescale`
- `resolution` 或 `codedResolution`
- `initFragment.sha256`

当两个表示使用同一初始化段，但有效参数（包括清单声明）不同，会额外输出
`INIT_FRAGMENT_REUSED`。不同 init 字节即使语义参数相同也会输出
`INIT_FRAGMENT_MISMATCH`，因为切换需要重新初始化解码器，不属于无缝切换。

声明值与初始化段不一致时，逐表示输出：

- `TRACK_ID_DECLARATION_MISMATCH`
- `TRACK_HANDLER_DECLARATION_MISMATCH`
- `CODEC_DECLARATION_MISMATCH`
- `TIMESCALE_DECLARATION_MISMATCH`
- `RESOLUTION_DECLARATION_MISMATCH`

文本模式示例：

```text
[main] init-high.mp4
  track: id=1 handler=vide timescale=90000 resolution=1920x1080
  codec: avc1.640028 (High)
  reject CODEC_DECLARATION_MISMATCH: declared.codec avc1.4d4028 -> avc1.640028 (High)

[high <-> main] compatible=false
  minimal differences:
    codec.profile: avc1.640028 (High) -> avc1.4d4028 (Main)
      encoding profile differs
  rejected:
    CODEC_PROFILE_MISMATCH (codec.profile)
    INIT_FRAGMENT_REUSED (initFragment)
```

## Go API

```go
report, err := cmafswitch.AnalyzeManifestFile("switching-set.json")
```

调用方若已自行读取 segment 字节，可使用
`cmafswitch.ParseInit` 和 `cmafswitch.AnalyzeRepresentations`。
`Report`、`PairResult`、`Difference` 和 `Rejection` 都可直接 JSON 编码。
