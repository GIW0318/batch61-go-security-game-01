# batch61-go-game-dev-16

模块路径：`gsb/batch61-go-game-dev-16`
包名：`task`
实现文件：`reforge_affix_arbiter.go`
用例目录：`tests/`

## 题面

装备重铸后出现了词缀凭空消失、锁定的词缀也被替换的情况；有玩家对同一件装备连续提交两次预览，材料被扣了两份；还有装备在强化之后仍按旧预览完成替换，前后词缀对不上。需要在模块 `gsb/batch61-go-game-dev-16` 的文件 `reforge_affix_arbiter.go` 中实现包名 `task`、核心类型 `ReforgeAffixArbiter` 的重铸裁决：登记装备与词缀、维护锁定集合、生成预览、提交或作废预览，并管理材料余额与装备版本。

公开接口：NewReforgeAffixArbiter(cfg ReforgeConfig) *ReforgeAffixArbiter；Config() ReforgeConfig；AddShards(amount int) error；Shards() int；RegisterEquipment(equipmentID string, affixes []Affix) error；Affixes(equipmentID string) ([]Affix, error)；Version(equipmentID string) (int, error)；LockAffix(equipmentID string, slot int) error；UnlockAffix(equipmentID string, slot int) error；Locks(equipmentID string) int；SetPool(pool []Affix) error；PreviewReforge(equipmentID string) (ReforgePreview, error)；CommitPreview(previewID string) (ReforgeResult, error)；DiscardPreview(previewID string) error；UpgradeEquipment(equipmentID string) (int, error)；Stats() ReforgeStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 装备标识与词缀标识都必须非空，每件装备至少一条词缀且同一装备内不得重复；重复登记返回 ErrEquipmentExists。
2. 槽位从 0 开始且必须小于词缀条数；重复锁定返回 ErrSlotLocked，未锁定槽位执行解锁返回 ErrSlotUnlocked。
3. 锁定数不得超过 MaxLocks，达到上限后继续锁定返回 ErrLockLimit；锁定数恰好等于上限时发起重铸同样必须拒绝并返回 ErrLockLimit，且不扣材料、不生成预览号。
4. 每次预览只替换未锁定槽位，按槽位从小到大取用池序列；若池中下一条词缀与装备上仍保留的词缀重复，则跳过该条继续向后取用，保证结果不与保留词缀重复。
5. 单次消耗等于基础消耗加上锁定数乘以每锁递增消耗；材料不足时拒绝预览并返回 ErrInsufficientShards，不得占用预览号。
6. 预览记录生成时的装备版本；提交时装备版本已经变化则预览作废并返回 ErrPreviewStale，装备词缀保持原样。
7. 提交要么把所有未锁定槽位一次替换完成，要么完全不动；池序列不足以填满全部未锁定槽位时返回 ErrPoolExhausted 且不推进序列、不扣材料；提交成功后装备版本加一。
8. 同一预览号重复提交只应用一次：后续提交返回首次提交的结果，不重复扣材料，也不再次推进池序列。
9. 已作废的预览号再次提交返回 ErrPreviewDiscarded；作废已提交的预览返回 ErrInvalidRequest；未知预览号返回 ErrPreviewUnknown。
10. UpgradeEquipment 把装备版本加一并作废该装备全部待提交预览，返回新版本号。
11. 同一件装备同时只允许一个待提交预览，生成新预览时旧预览自动作废且不消耗材料。
12. 快照必须保留构造配置、装备词缀、锁定集合、装备版本、材料余额、池序列位置与全部预览状态；恢复后已提交预览不得变回待提交，池序列不得回到快照前的位置。

硬约束：提交必须整体生效，不能出现只替换一部分槽位的中间状态；同一预览号的并发提交只能结算一次；锁定数与单次消耗都受配置上限约束，达到边界必须失败关闭；槽位顺序、池序列顺序和预览结果必须完全确定，同一输入在任何调用顺序下结果一致。

请交回锁定词缀在预览前后的取值、同一预览号两次提交后的材料余额，以及恢复快照后待提交预览的提交结论。

## 运行方式

```bash
go test ./...
```
