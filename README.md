# kdmaudit：加密 DCP 的 KDM 标识审计

媒体完整性检查（ASSETMAP/PKL 尺寸与哈希）全绿，并不意味着放映机能够解密。
`kdmaudit` 在**不解析任何真实凭据内容**的前提下，交叉核对包清单、加密资产的
KeyId 与 KDM 接收方证书标识，直接输出哪些放映机会被阻断、缺哪个密钥标识。

```sh
go test ./...
go run ./cmd/kdmaudit testdata/demo_manifest.json
go run ./cmd/kdmaudit --json --severity error testdata/demo_manifest.json
```

演示包 `testdata/demo_manifest.json` 中媒体层报告 `media_complete`，但：

- `proj-sh-02`（上海 Grand Cinema 7 厅）：KDM 接收方记录缺少证书指纹
  （`kdm_recipient_cert_missing`），KDM 无法寻址 → 无法解密。
- `proj-bj-01`（北京 Lightbox 1 厅）：KDM 未投送 reel2 视频的 KeyId
  （`kdm_key_delivery_gap`）→ 该 reel 无法解密。
- `proj-sh-01` 证书标识与密钥投送齐全，可正常解密；`proj-gz-01` 不在本次
  发行范围，不参与判定。

三层检查、全部诊断码与安全边界见 `docs/design.md`。仅使用 Go 标准库。
