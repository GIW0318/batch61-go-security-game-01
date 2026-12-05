# batch61-go-game-dev-04

模块路径：`gsb/batch61-go-game-dev-04`
包名：`task`
实现文件：`socket_gem_binder.go`
用例目录：`tests/`

## 题面

装备镶嵌槽在替换宝石时背包与槽位同时丢东西：背包已满时替换失败，但旧宝石已经从槽里移出；同一族系的第二颗宝石仍被装进另一槽，装备属性出现两条同族加成；拆解折损后的宝石数量向上取整，退回数量比原数量多。玩家无法确认槽位里是哪颗宝石，背包数量也与拆解前不符。需要在模块 gsb/batch61-go-game-dev-04 的文件 socket_gem_binder.go 中实现包名 task、核心类型 SocketGemBinder 的宝石镶嵌：背包登记、装备与镶嵌槽登记、装入、替换、拆解、族系上限与快照恢复。

公开接口：NewSocketGemBinder(cfg SocketConfig) *SocketGemBinder；Config() SocketConfig；AddGem(gemID, family string, quantity int) error；Backpack() []GemStack；RegisterEquipment(equipmentID string, socketCount int) error；Bind(requestID, equipmentID string, socketIndex, quantity int, gemID string) (BindResult, error)；Replace(requestID, equipmentID string, socketIndex, quantity int, gemID string) (BindResult, error)；Remove(requestID, equipmentID string, socketIndex int) (RemoveResult, error)；Inspect(equipmentID string) (Equipment, bool)；Stats() SocketStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：1) 背包登记要求宝石标识与族系非空、数量为正，否则返回 ErrInvalidRequest；同一标识重复登记且族系一致时累加数量，族系不一致返回 ErrGemFamilyMismatch；背包按宝石标识计槽，槽数受 BackpackSlots 限制，新标识超过上限返回 ErrBackpackFull，非正上限表示不限制。2) 装备标识为空、槽数为零或超过 MaxSockets 时注册返回 ErrInvalidRequest；装备标识重复返回 ErrEquipmentExists；每个槽初始为空，序号从零开始。3) 装入要求请求号、装备标识、宝石标识非空，数量为正，槽序号有效，否则返回 ErrInvalidRequest；装备不存在返回 ErrEquipmentNotFound；宝石不在背包返回 ErrGemNotFound；请求数量超过背包可用数量返回 ErrInsufficientGems。4) 装入到已占用槽必须返回 ErrSocketOccupied，必须走替换；装入成功后从背包扣减数量，宝石归零时移除该背包槽，槽位记录宝石标识、族系与数量。5) 同一装备内同一族系的宝石数量不得超过 MaxFamilyGems；超过时返回 ErrFamilyLimit 且不扣背包；非正上限表示不限制。6) 替换要求目标槽已占用，空槽返回 ErrSocketEmpty；新宝石必须在背包中且数量足够；替换先移除旧宝石再装入新宝石，两步必须在一次调用内完成。7) 替换失败时槽位、背包与请求号记录均不得改变；旧宝石按配置的折损比例退回背包，退回数量向下取整；若背包无位置容纳退回宝石则返回 ErrBackpackFull 且旧宝石仍留在槽内。8) 同一请求号只生效一次，重复提交返回首次结果并把重放标记置为真；失败的请求不占用请求号；不同请求号分别结算。9) Remove 只对已占用槽生效，空槽返回 ErrSocketEmpty；拆解按配置的折损比例退回宝石，退回数量向下取整；退回后槽位转为空；若背包没有位置容纳退回的宝石标识则返回 ErrBackpackFull 且槽位不变。10) 拆解与替换退回数量计入背包对应标识；背包中同标识同族系合并为一槽；族系上限按当前装备全部已占用槽统计，替换时先移除旧宝石再判断新宝石。11) Stats 统计装备数、槽位总数、已占用槽、背包槽数、背包宝石总数、装入次数、替换次数与拆解次数；Backpack 按宝石标识稳定排序返回只读快照；Inspect 返回装备各槽的只读状态。12) 快照必须保留配置、背包全部槽、装备槽位与请求号记录；恢复后槽位、族系计数与重放结论保持不变；Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有内容不变。

硬约束：替换要么完整生效要么完全不变，失败不得让旧宝石离开槽位或让背包少料（原子性）；同一请求号只生效一次（幂等/顺序）；背包槽数、镶嵌槽数与同族系宝石数受上限约束，超限失败关闭（上限/预算）。请交回背包已满时替换失败后的槽位与背包状态、同族系宝石再次装入的判定，以及拆解退回数量与槽位清空结果。

## 运行方式

```bash
go test ./...
```
