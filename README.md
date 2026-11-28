# livedrm

直播内容密钥轮换的 DRM 状态机（纯 Go，仅标准库）。解决三个问题：

- PSSH 盒子、SGPD/SBGP sample group 与许可证轮换通告**到达顺序不一致**时的对账；
- 轮换后**拒绝用旧 epoch 的密钥解密新 epoch 的样本**（`ErrStaleKey`）；
- 暂停期间许可过期后，恢复播放时**强制重验时钟**，续期前保持 `Paused`。

状态图见 [`docs/state-machine.md`](docs/state-machine.md)。

## 结构

```
drm/
  types.go       # KeyID/EpochID、License、epoch 相位与快照
  errors.go      # 哨兵错误（StaleKey、PSSHNotReady、LicenseExpired ...）
  session.go     # Session、epoch 簿记与 key ID -> epoch 绑定
  signaling.go   # AnnounceRotation / ObservePSSH / ObserveSampleGroup / InstallLicense
  playback.go    # Start/Pause/Resume/Stop 与 SubmitSample 解密闸门
  snapshot.go    # 只读状态快照
  crypto.go      # 闸门通过后的 AES-CTR 实际加解密
cmd/demo/        # 脚本化端到端演示（假时钟）
docs/            # Mermaid 状态图与时序图
```

## 运行

```bash
go test ./...        # 单元测试（含 -race）
go run ./cmd/demo    # 轮换 / 乱序 / 旧密钥拒绝 / 暂停过期恢复 全流程
```

## 闸门规则摘要

样本只有在满足全部条件时才授权解密：会话处于 `Playing`；epoch 已知且
样本序列单调；样本 key ID 精确绑定到该 epoch；PSSH 与 sample group 均已
观测；许可证存在且 `NotBefore <= now < NotAfter`。三平面齐备的 epoch 相位
为 `Armed`，许可过期后转为 `Expired`，同 epoch/key 续期可重新 `Armed`。
