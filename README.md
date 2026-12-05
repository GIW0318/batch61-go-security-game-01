# batch61-go-game-dev-12

模块路径：`gsb/batch61-go-game-dev-12`
包名：`task`
实现文件：`trap_placement_warden.go`
用例目录：`tests/`

## 题面

同一帧里两名防守者各自看到陷阱已经引爆，结算却只应有一次；陷阱刚放下的那一帧就被敌方触发请求命中；布置数量达到上限后，替换旧陷阱要么两边都失败，要么新材料被扣了而旧陷阱还留在原地。范围是 `gsb/batch61-go-game-dev-12` 的 `trap_placement_warden.go`，包名 `task`，核心类型 `TrapPlacementWarden`，负责陷阱布置、武装倒计时、到期、材料扣减、同帧触发结算与状态快照。

公开接口：NewTrapPlacementWarden(cfg WardenConfig) *TrapPlacementWarden；Config() WardenConfig；DepositMaterial(campID string, amount int) error；Material(campID string) int；PlaceTrap(spec TrapSpec) (TrapInfo, error)；ReplaceTrap(campID, oldTrapID string, spec TrapSpec) (TrapInfo, error)；RemoveTrap(campID, trapID string) error；AdvanceFrame() (WardenFrame, error)；Trigger(campID, targetID string, x, y float64) ([]TriggerRecord, error)；Trap(campID, trapID string) (TrapInfo, bool)；Traps(campID string) []TrapInfo；Stats() WardenStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 阵营编号与陷阱编号必须非空，坐标必须有限，半径必须为正，武装帧数与到期帧数不得为负，伤害必须为正，费用不得为负，否则返回 ErrInvalidTrap；重复陷阱编号返回 ErrTrapExists。
2. 每个阵营初始材料为 MaterialPerCamp；DepositMaterial 只接受正数且阵营编号非空，否则返回 ErrInvalidRequest；未知阵营的 Material 返回初始值。
3. PlaceTrap 先校验规格、编号、同阵营活动陷阱上限和材料余额，全部通过后才扣材料并落位；任一失败不得留下陷阱或扣减材料。
4. 落位时 PlacedFrame 为当前帧，ArmedFrame 为当前帧加武装帧数，ExpireFrame 为 ArmedFrame 加到期帧数；到期帧数为 0 表示不到期；武装帧数为 0 时落位即已武装。
5. AdvanceFrame 每次推进一帧，按陷阱编号升序处理武装与到期，本帧触发次数清零；同一帧同时达到武装与到期的陷阱以到期为准。
6. 武装帧数未走完的陷阱不能触发；武装完成前一帧的触发请求不得结算伤害，陷阱保持武装中状态。
7. Trigger 只考虑本阵营、已武装且距离不超过半径的陷阱；没有符合条件的陷阱时返回空结果且不消耗本帧触发次数。
8. 同一目标在同一帧被多个已武装陷阱覆盖时，只结算距离最近的陷阱；距离相同时取陷阱编号较小者。
9. 每次成功触发只结算一个陷阱，陷阱转为已触发，同帧触发次数加一；超过 MaxTriggersPerFrame 时返回 ErrTriggerBudget 且不结算。
10. 布置数量达到上限时，ReplaceTrap 允许用新陷阱替换本阵营一个活动陷阱；新材料不足或新编号冲突时旧陷阱与余额都保持不变，成功时旧陷阱移除、费用扣减、新陷阱落位在同一原子步骤内完成。
11. 快照必须保留帧号、各阵营材料余额、全部陷阱的编号、阵营、种类、坐标、半径、状态、落位/武装/到期帧、伤害与费用，以及本帧触发次数；恢复后从原帧号继续；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变。

硬约束：上限/预算（同阵营活动陷阱数与单帧触发次数都有上限，拒绝时必须失败关闭）；帧序（武装、到期与触发选择按编号和距离稳定排序，不随调用顺序变化）；原子性（布置、替换与材料扣减要么同时成功，要么都不生效）；快照/恢复（帧号、材料余额、陷阱状态与同帧触发次数必须随快照往返）。

请交回武装完成前后各一帧的陷阱状态与触发次数、替换失败时旧陷阱与原余额的对照，以及快照恢复后同帧触发上限的剩余次数。

## 运行方式

```bash
go test ./...
```
