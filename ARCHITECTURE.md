# 离线许可 / 播放位置 / 设备时钟证据栈

## 问题背景

设备恢复出厂设置后，RTC（本地墙上时钟）可能跳回很早的日期，于是出现两类互相矛盾的本地状态：

- 离线许可依据墙上时钟判断“已过期/未生效”；
- 最后播放位置的采样时间显示内容是在“未来”播放的。

本地墙上时钟可被用户或回厂流程任意改写，**不能作为信任根**。本方案不直接读取墙上时钟做授权决策，而是重建三类可核验证据，再由策略引擎统一裁决。

## 信任模型

| 证据 | 信任来源 | 防篡改手段 |
| --- | --- | --- |
| 设备时钟 | 外部可信锚点（NTP/服务器签名时间区间）+ 跨重启单调累计器 | 追加日志 + HMAC + 哈希链 |
| 许可 epoch | 服务器签发的 grant/extend/revoke/supersede 事件 | 同上；撤销记录即时生效且不可删除 |
| 媒体采样位置 | 媒体自身单调时基（毫秒）+ 采集时的单调累计值 | 每媒体独立采样哈希链；回退区分为 seek 与 regression |

所有状态都只存在于一个**追加式证据日志**中（`evidence.log`），各子系统在启动时纯靠重放日志重建状态。另有 `evidence.pin` 记录已验证的日志头（seq + hash），删除/截断日志会同时造成断链与 pin 失步。

## 模块

- `offlineplay/evidence.py` — 哈希链 + HMAC 记录、重放验证、pin 高水位、篡改检出；污染后拒绝追加。
- `offlineplay/keystore.py` — 设备绑定的 HMAC 密钥，支持轮换，旧记录仍可验证。
- `offlineplay/clock.py` — `ClockSource` 抽象与 `SimulatedClock`；墙上时钟回退只记录 `clock_rollback` 证据；`trusted_interval()` 基于锚点与单调累计给出可信时间区间 `[low, high]`。
- `offlineplay/license.py` — 可撤销许可 epoch 事件流；整个可信区间必须落入许可窗口才判可用，跨边界返回时间不确定。
- `offlineplay/position.py` — 播放采样证据链；无 token 的位置回退标记为 `regression`。
- `offlineplay/policy.py` — 裁决引擎，输出 `resume` 或 `read_only`（带稳定 reason 码与中文提示）。
- `offlineplay/device.py` — 门面，串联持久化与各子系统。

## 裁决规则（安全优先）

按顺序检查，任一不通过即进入只读：

1. 证据日志完整性（哈希链、HMAC、pin）——`TAMPER_DETECTED`
2. 存在可信时钟锚点——`CLOCK_NO_TRUSTED_ANCHOR`
3. 许可 epoch 未撤销且整个可信区间在有效期内——`LICENSE_TIME_UNCERTAIN` / `LICENSE_EXPIRED` / `LICENSE_NOT_YET_VALID`
4. 存在播放采样且采样链完整——`NO_PLAYBACK_EVIDENCE` / `POSITION_CHAIN_BROKEN` / `POSITION_UNEXPLAINED_REGRESSION`
5. 跨视图一致性：媒体在许可范围内、epoch 未被取代、采样单调时序与锚点不矛盾

墙上时钟发生回退本身**不**触发只读；它只是一条告警 `wall_clock_rollbacks=N`。只要锚点 + 单调累计仍能把当前时间约束在许可窗口内，就允许安全续播。无法排除过期可能时，一律只读。

## 使用

```python
from offlineplay import OfflineDevice, SimulatedClock

clock = SimulatedClock(wall=1_000_000.0)
device = OfflineDevice("/var/lib/offlineplay", "device-A1", clock)

device.anchor_trusted_time(999_998.0, 1_000_002.0, "ntp")
device.licenses.grant("e1", ["movie-x"], 900_000.0, 2_000_000.0, "server")
device.record_playback("movie-x", 12_500, 120_000)

verdict = device.decide("movie-x")
if verdict.can_resume:
    start_at = verdict.resume_position_ms
else:
    show_read_only_prompt(verdict.reason, verdict.message)
```

端到端演示：`python3 demo.py`；测试：`python3 -m unittest discover -s tests`。

## 可逆性

系统不修改历史记录。纠正错误状态通过追加补偿事件完成：

- 撤销许可：追加 `license_revoke`，epoch 立即失效；
- 延长/替换：追加 `license_extend` / `license_supersede`；
- 用户拖动进度：携带 `seek_token` 追加采样，回退被标记为合法 `seek`；
- 时钟恢复可信：追加新的 `clock_anchor`，可信区间随之重新收敛。

## 边界与假设

- HMAC 密钥保存在本地文件，仅能检测静默篡改，无法对抗完全控制存储并替换密钥的攻击者；生产部署应放入 TEE/安全元件或由服务器签名证据。
- 单调累计依赖硬件/OS 提供的跨重启单调时钟（或安全存储计数器）；`SimulatedClock` 仅用于演示与测试。
- 锚点由 NTP 或带签名的服务器响应提供，锚点区间宽度直接决定授权判断的保守程度。
