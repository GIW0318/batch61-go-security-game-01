# batch61-go-safety-sys-04

模块路径：`gsb/batch61-go-safety-sys-04`
包名：`task`
实现文件：`volume_keyslot_registry.go`
用例目录：`tests/`

## 题面

某加密卷在只剩一个可用密钥位时仍接受了删除请求，卷随后无法解锁；另一次轮换中，新口令尚未写入卷头，旧密钥位就被退役；卷头摘要不匹配的登记还悄悄占掉了一个空位。密钥位的状态、卷头摘要与解锁裁决没有绑定在同一次提交里，需要在模块 gsb/batch61-go-safety-sys-04 的文件 volume_keyslot_registry.go 中实现包名 task、核心类型 VolumeKeyslotRegistry 的密钥位登记与解锁。

公开接口：NewVolumeKeyslotRegistry(cfg KeyslotConfig) *VolumeKeyslotRegistry；Config() KeyslotConfig；SetNow(now time.Time)；Initialize(headerDigest string) error；Status() VolumeStatus；Enroll(passphrase string, purpose SlotPurpose, headerDigest string) (Keyslot, error)；Rotate(slotID int, newPassphrase string, headerDigest string) (Keyslot, error)；ChangePassphrase(slotID int, oldPassphrase, newPassphrase, headerDigest string) error；Retire(slotID int, headerDigest string) error；Wipe(slotID int) error；Unlock(passphrase string) (UnlockResult, error)；Slots() []Keyslot；AuditLog() []KeyslotEvent；Stats() KeyslotStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. Initialize 要求卷头摘要非空、密钥位总数与每位尝试上限为正；只能初始化一次，重复返回 ErrVolumeInitialized；初始化后全部密钥位空闲、卷处于未解锁状态。
2. 未初始化时登记、轮换、改口令、删除、擦除与解锁返回 ErrVolumeNotInitialized；卷头摘要与当前值不符的登记、轮换、改口令与删除返回 ErrHeaderMismatch，整组变更不落地。
3. Enroll 要求口令非空、用途合法，按编号最小的空闲位登记；无空闲位返回 ErrNoFreeSlot；成功后该位进入活动状态并记录用途与递增代际。
4. Unlock 按编号升序尝试活动且未被限制的位；命中即清零该位失败计数并解锁；未命中时每个尝试过的位失败计数加一，达到上限后该位被限制；没有可用位返回 ErrVolumeLocked，口令不符返回 ErrUnlockDenied。
5. ChangePassphrase 只对活动位生效，旧口令不符返回 ErrPassphraseMismatch，新口令必须非空；成功后失败计数清零并递增代际。
6. Rotate 必须有空闲位；先把新口令写入新位并置为活动，再把旧位退役；没有空闲位返回 ErrNoFreeSlot 且旧位保持可用。
7. Retire 只对活动位生效；删除后必须至少还剩一个活动且未被限制的位，否则返回 ErrLastUsableSlot；被退役位的口令凭据被清空。
8. Wipe 只对退役位生效，擦除后该位回到空闲池并可再次登记；对活动位或已空闲位擦除返回 ErrSlotNotRetired。
9. 快照保留卷头摘要、解锁状态、全部密钥位的用途、代际、失败计数与限制状态以及审计；恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变。
10. 并发登记必须严格受密钥位总数约束，同一空闲位不得被两次登记；成功数量与密钥位总数一致，其余返回 ErrNoFreeSlot。
11. 解锁结果在同一口令命中多个位时固定选择编号最小的位；审计事件按发生顺序编号且不记录口令内容，时间取自模块时钟，统计返回位总数与各状态数量、解锁与拒绝计数。

硬约束：卷头写入与密钥位状态必须在同一代际一次提交，轮换时新位未可用前旧位不得退役（并发/原子）；密钥位用途、代际、失败计数、限制状态与卷头摘要必须随快照完整往返，恢复失败不得破坏现有状态（快照/恢复）；密钥位总数与每位口令尝试次数由配置封顶（上限/预算）；同一口令命中多个位时固定按编号最小者解锁（确定性/顺序）。

请交回卷头摘要不符后的位状态、轮换前后的解锁结果，以及一次快照往返后仍能命中的密钥位编号。

## 运行方式

```bash
go test ./...
```
