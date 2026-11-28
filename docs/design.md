# 加密 DCP 的 KDM 标识审计器

`kdmaudit` 回答一个具体问题：**媒体文件全部完整的加密 DCP，哪些放映机仍然无法
解密**。媒体完整性（ASSETMAP/PKL 的尺寸与哈希）与 KDM 可达性是两个独立事实，
哈希全绿不代表任何一台放映机拿得到内容密钥。

## 安全边界：不解析真实凭据

工具只处理**不透明标识符**，从不接触凭据内容：

- `certThumbprint` / `certIssuer` / `certSerial` 只做存在性与字符串相等比较，
  不做 X.509 解析、不验证证书链、不读取公钥。
- `keyId` 只是 KDM 用来寻址内容密钥的标识（URN 字符串），不是密钥本身。
- 不解析 KDM 的加密载荷，不持有、不解码任何私钥或明文内容密钥。
- 哈希字段按字符串比对，工具本身不计算真实 MXF 字节的摘要。

## 输入模型

见 `internal/model/types.go` 与 `testdata/*.json`，对应真实 DCP 发行链路中的
ASSETMAP + PKL + CPL + KDM 接收方计划：

- `assets[]`：ASSETMAP/PKL 条目，含声明尺寸/哈希与实际尺寸/哈希、是否加密、
  MXF 加密描述符里的 `keyId`。
- `composition.reels[].resources[]`：CPL 资源对资产的引用及其声明的 `keyId`。
- `kdm.recipients[]`：每台放映机一条接收方记录，含证书指纹与该 KDM 实际投送
  的 `keyId` 集合。
- `projectors[]`：本次发行范围内的放映机及其在档证书指纹。

## 三层检查与诊断码

### 1. 媒体层（media）

- `media_size_mismatch`（error）：实际尺寸与 PKL 声明不符。
- `media_hash_mismatch`（error）：实际哈希与 PKL packed hash 不符。
- `media_hash_declaration_missing`（error）：被 CPL 引用的资产没有哈希声明。
- `media_asset_missing`（error）：CPL 引用了 ASSETMAP 中不存在的资产。
- `media_complete`（info）：以上全部通过。**本任务场景中该项为绿。**

### 2. 加密资产层（encryption）

- `encrypted_asset_keyid_missing`（error）：加密 essence 没有 KeyId，任何 KDM
  都无法寻址它的内容密钥。
- `cpl_resource_keyid_missing`（error）：CPL 资源未声明 KeyId。
- `keyid_mismatch`（error）：CPL 资源 KeyId 与 MXF 加密描述符 KeyId 不一致，
  KDM 按其中一个标识投送的密钥在另一侧无法命中。

### 3. KDM 层（kdm）

- `kdm_cpl_mismatch`（error）：KDM 计划寻址的 CPL 与包内 CPL 不是同一个。
- `kdm_duplicate_recipient`（error）：同一放映机出现多条接收方记录。
- `kdm_recipient_cert_missing`（error）：**接收方缺少 KDM 寻址所需的证书标识
  （指纹），KDM 无法生成/投送到该设备**——本任务的核心缺陷。
- `kdm_recipient_cert_mismatch`（error）：接收方指纹与放映机在档证书不一致，
  KDM 会被投给错误的信任锚，目标设备解密失败。
- `kdm_key_delivery_gap`（error）：接收方 KDM 未包装 CPL 所需的某个 KeyId，
  对应 reel 无法解密（画面或声音缺腿）。
- `kdm_recipient_missing`（error）：发行范围内的放映机根本没有接收方记录。

## 放映机影响判定

对每台 `inRelease=true` 的放映机输出一条 `projectorImpacts`：

- 无接收方记录 → 阻断，缺失全部所需 KeyId。
- 接收方证书指纹缺失或与在档指纹不符 → 阻断。
- 投送集合未覆盖全部所需 KeyId → 阻断，并列出缺失的 KeyId。
- 以上均无 → `canDecrypt=true`。

`inRelease=false` 的设备不在本次发行范围，不参与判定。

## 用法与退出码

```sh
go test ./...
go run ./cmd/kdmaudit testdata/demo_manifest.json
go run ./cmd/kdmaudit --json --severity error testdata/demo_manifest.json
```

退出码：存在 error 级诊断为 1；manifest 非法或参数错误为 2；否则 0。
