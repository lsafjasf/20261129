# 直播密钥轮换状态图：PSSH、Sample Group 与 License Epoch

直播播放中途轮换内容密钥时，三个 DRM 平面可能以任意顺序到达，且 PSSH
盒子与 SGPD/SBGP sample group（含 key ID）经常跨分片乱序：

- **控制平面**：轮换通告 `AnnounceRotation`、许可证响应 `InstallLicense`；
- **PSSH 平面**：媒体容器中的 Protection System Specific Header；
- **Sample Group 平面**：把单个样本绑定到 key ID 的 `SGPD`/`SBGP` 描述。

`drm.Session` 把三个平面按 **license epoch** 对账。一个 epoch 只有在
PSSH、sample group、许可证三者全部到齐且互相一致时才进入 `Armed`，样本
才能通过解密闸门。任何平面缺失都不会回退到旧 epoch 的密钥。

## 1. 播放会话生命周期

```mermaid
stateDiagram-v2
    [*] --> Idle: NewSession()
    Idle --> Playing: Start()
    Playing --> Paused: Pause(now)
    Paused --> Playing: Resume(now)\n活动 epoch 许可有效
    Paused --> Paused: Resume(now)\n许可过期 → ErrLicenseExpired\nInstallLicense 续期后重试
    Playing --> Stopped: Stop()
    Paused --> Stopped: Stop()
    Idle --> Stopped: Stop()
    Stopped --> [*]
```

`SubmitSample` 只在 `Playing` 状态接受；`Paused` 返回
`ErrSessionNotPlaying`，`Stopped` 返回 `ErrStopped`。

## 2. 单个 License Epoch 的对账相位

```mermaid
stateDiagram-v2
    [*] --> Empty
    Empty --> PSSHOnly: ObservePSSH(epoch)
    Empty --> GroupOnly: ObserveSampleGroup(epoch)\n数据面先到（乱序）
    Empty --> Signaling: InstallLicense\n但 PSSH/Group 仍缺失时停在中间态

    PSSHOnly --> Signaling: ObserveSampleGroup
    PSSHOnly --> PSSHOnly: InstallLicense\n仍等待 sample group

    GroupOnly --> Signaling: ObservePSSH\n对账乱序到达的 PSSH
    GroupOnly --> GroupOnly: InstallLicense\n仍等待 PSSH

    Signaling --> Armed: InstallLicense\n许可窗口覆盖 now

    Armed --> Expired: now >= NotAfter\n（暂停期间时钟继续走）
    Expired --> Armed: InstallLicense\n同 epoch/key 续期，新窗口有效

    Armed --> [*]: 轮换到下一 epoch\n旧 epoch 保留以解密缓冲尾片
```

相位由三个布尔量与许可时钟派生（见 `drm/epochState.phaseAt`）：

| 相位 | PSSH | Sample Group | License | 许可有效 |
| --- | --- | --- | --- | --- |
| `Empty` | 否 | 否 | 否 | - |
| `PSSHOnly` | 是 | 否 | 任意 | - |
| `GroupOnly` | 否 | 是 | 任意 | - |
| `Signaling` | 是 | 是 | 否/有 | - |
| `Armed` | 是 | 是 | 是 | 是 |
| `Expired` | 是 | 是 | 是 | 否 |

## 3. 样本解密闸门（拒绝旧密钥解新样本）

```mermaid
flowchart TD
    A[SubmitSample] --> B{会话 Playing?}
    B -- 否 --> R0[ErrSessionNotPlaying / ErrStopped]
    B -- 是 --> C{epoch 已知?}
    C -- 否 --> R1[ErrUnknownEpoch]
    C -- 是 --> D{序列在 epoch 内单调?}
    D -- 否 --> R2[ErrOutOfOrder]
    D -- 是 --> E{key ID 绑定到本 epoch?}
    E -- 绑定到更旧 epoch --> R3[ErrStaleKey\n绝不回退旧密钥]
    E -- 绑定到其他 epoch --> R4[ErrKeyMismatch]
    E -- 一致/尚未绑定 --> F{PSSH 已观测?}
    F -- 否 --> R5[ErrPSSHNotReady]
    F -- 是 --> G{sample group 已观测?}
    G -- 否 --> R6[ErrSampleGroupNotReady]
    G -- 是 --> H{许可证存在?}
    H -- 否 --> R7[ErrLicenseMissing]
    H -- 是 --> I{NotBefore <= now < NotAfter?}
    I -- 否 --> R8[ErrLicenseExpired]
    I -- 是 --> J[授权通过\n调用方执行 AES-CTR]
```

关键不变量：

1. **key ID 与 epoch 一对一绑定**（`keyBind` 表）。新 epoch 的样本若携带
   旧 epoch 的 key ID，直接返回 `ErrStaleKey`，不存在“先用旧密钥顶一下”
   的路径；同一 key ID 跨 epoch 复用返回 `ErrKeyMismatch`。
2. **三平面齐备才 Armed**。PSSH 与 sample group 谁先到都可以，后到者把
   相位从 `PSSHOnly`/`GroupOnly` 推进到 `Signaling`，等待许可证后 `Armed`。
3. **旧 epoch 不立即丢弃**。已 Armed 的旧 epoch 仍可解密延迟到达的缓冲
   尾片，只要其许可仍在有效期；但它永远不能解密更新 epoch 的样本。

## 4. 暂停 / 恢复与许可过期

```mermaid
sequenceDiagram
    participant Player
    participant Session as drm.Session
    participant LS as License Server

    Player->>Session: Pause(t1)
    Note over Session: state = Paused, 记录 pausedAt
    Note over Session: 墙钟继续流逝，许可 NotAfter 到期
    Player->>Session: Resume(t2)
    Session->>Session: 活动 epoch license.ValidAt(t2)?
    Session-->>Player: ErrLicenseExpired（保持 Paused）
    Player->>LS: 续期请求
    LS-->>Player: 同 epoch/key 新窗口许可证
    Player->>Session: InstallLicense(renewed)
    Session->>Session: phase Expired -> Armed
    Player->>Session: Resume(t2)
    Session-->>Player: state = Playing
```

所有时间敏感接口都接收显式 `now time.Time` 而非读取系统时钟，因此暂停
多久、许可在哪个瞬间过期都是确定性的，可在测试中精确复现
（见 `drm/lifecycle_test.go` 的 `TestPauseResumeRejectsExpiredLicense`）。

## 5. 代码映射

| 图中元素 | 代码位置 |
| --- | --- |
| 会话生命周期 | `drm/session.go`、`drm/playback.go` |
| Epoch 相位与对账 | `drm/types.go`（`epochState.phaseAt`）、`drm/signaling.go` |
| 密钥绑定 / 旧密钥拒绝 | `drm/session.go`（`bindKey`）、`drm/playback.go`（`checkSampleKey`） |
| 解密闸门顺序 | `drm/playback.go`（`SubmitSample`） |
| 暂停恢复重验 | `drm/playback.go`（`Pause`/`Resume`） |
| AES-CTR 实际解密 | `drm/crypto.go`（闸门通过后调用） |
| 端到端脚本 | `cmd/demo/main.go`（`go run ./cmd/demo`） |
