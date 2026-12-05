# batch61-go-game-dev-19

模块路径：`gsb/batch61-go-game-dev-19`
包名：`task`
实现文件：`safe_zone_supervisor.go`
用例目录：`tests/`

## 题面

安全区进入收缩阶段后边界突然跳变，圈外单位没有按阶段累计伤害，回到圈内后仍在持续掉血；同一帧多次推进还会让边界来回抖动。同一段回放里，边界位置、单位判定与伤害数字互相矛盾，观众无法确认哪一帧的圈才是准的。需要在模块 `gsb/batch61-go-game-dev-19` 的文件 `safe_zone_supervisor.go` 中实现包名 `task`、核心类型 `SafeZoneSupervisor` 的安全区监督：登记阶段表、维护圈心与半径、按逻辑帧推进收缩、结算圈外伤害并提供快照恢复。

公开接口：NewSafeZoneSupervisor(cfg SafeZoneConfig) *SafeZoneSupervisor；Config() SafeZoneConfig；SetStages(stages []ZoneStage) error；AddUnit(unitID string, x, y float64) error；RemoveUnit(unitID string) error；MoveUnit(unitID string, x, y float64) error；Advance(frame int64) (ZoneState, error)；Current() ZoneState；Unit(unitID string) (UnitStatus, error)；Stats() ZoneStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 阶段表不得为空；每阶段收缩帧必须为正、保持帧不得为负、目标半径必须为正且严格小于前一阶段半径，否则返回 ErrInvalidRequest。
2. 单位标识必须非空且不可重复，重复登记返回 ErrUnitExists；移除或查询未知单位返回 ErrUnitUnknown。
3. 初始状态为等待，半径为初始半径，阶段为 0，帧为 0；没有配置阶段表时不得推进边界。
4. Advance 只能向更大的帧推进，回退返回 ErrFrameOrder；同一帧重复推进视为成功，不得重复结算伤害。
5. 每阶段先在 ShrinkFrames 个帧内从上一半径线性插值到目标半径，上一半径取初始半径或上一阶段目标半径，插值按帧进行，收缩结束帧的半径必须等于目标半径。
6. 收缩完成后进入保持期，保持期内半径不变；保持期结束后下一阶段从下一帧开始收缩。
7. 全部阶段完成后进入 finished，半径保持最后目标半径，不再结算伤害。
8. 单位到圈心的距离大于半径加滞回带时判定为圈外，小于半径减滞回带时判定为圈内，滞回带宽度由 Hysteresis 给出；距离落在滞回带内时保持上一帧判定，不得每帧翻转。
9. 圈外单位每帧按当前阶段伤害值累计伤害，圈内单位不结算；累计值写入单位状态，同时累加总伤害。
10. 单位从圈外回到圈内时累计伤害清零，此后不再结算；再次出圈时从零重新累计。
11. 单帧处理的单位数受 MaxUnitsPerFrame 限制，超出返回 ErrFrameBudget 且整次推进不生效，帧号、半径与伤害都保持原样；宁可整帧失败，也不能只结算一部分单位。
12. 快照必须保留构造配置、阶段表、帧号、阶段、当前半径、单位位置与累计伤害；恢复后从快照帧继续推进，不得重算已结算帧或丢失圈外状态。

硬约束：边界半径必须按帧序确定性插值，同一目标帧只能被结算一次；帧预算拒绝必须整体不生效，不能出现半径已推进而伤害未结算的中间状态；单位圈内外判定必须单调，滞回带内不得来回切换；快照恢复后阶段、半径与累计伤害必须与恢复前一致。

请交回收缩中段的边界半径、圈外单位在连续帧上的累计伤害、圈内单位回到圈心后的累计伤害，以及恢复快照后继续推进得到的圈层阶段。

## 运行方式

```bash
go test ./...
```
