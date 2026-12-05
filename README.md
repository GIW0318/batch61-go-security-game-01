# batch61-go-game-dev-05

模块路径：`gsb/batch61-go-game-dev-05`
包名：`task`
实现文件：`projectile_ballistic_solver.go`
用例目录：`tests/`

## 题面

抛射体穿透多个目标时，同一帧的命中顺序与伤害归属错乱：两个目标重叠时后进入者先被结算，穿透次数只扣一次，两个目标却都掉血；射程边界与目标重叠处先判落地再判命中，贴边目标永远打不中；穿透次数用尽后同帧剩余目标仍被结算。玩家看到的命中记录与实际穿透次数不符。需要在模块 gsb/batch61-go-game-dev-05 的文件 projectile_ballistic_solver.go 中实现包名 task、核心类型 ProjectileBallisticSolver 的抛射体推进：目标登记、发射、按帧分步推进、命中排序、穿透扣减、射程落地与快照恢复。

公开接口：NewProjectileBallisticSolver(cfg BallisticConfig) *ProjectileBallisticSolver；Config() BallisticConfig；SetFrame(frame uint64)；Frame() uint64；RegisterTarget(targetID string, center Vec2, radius float64) error；RemoveTarget(targetID string) error；Launch(projectileID string, origin, velocity Vec2, penetrations int, ttlFrames int) (Projectile, error)；AdvanceFrame() ([]HitRecord, error)；Inspect(projectileID string) (Projectile, bool)；Stats() BallisticStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：1) 目标标识为空、半径非正或圆参数非有限时返回 ErrInvalidRequest；目标标识重复返回 ErrTargetExists；目标总数不超过 MaxTargets，超过返回 ErrTargetBudget，非正上限表示不限制。2) 发射时抛射体标识为空、速度为零向量、穿透次数不为正或超过 MaxPenetrations、存活帧数不为正，返回 ErrInvalidRequest；标识重复返回 ErrProjectileExists；活跃抛射体数不超过 MaxProjectiles，超过返回 ErrProjectileBudget。3) 发射成功的抛射体从原点出发，记录速度、剩余穿透次数、发射帧与到期帧，状态为飞行中；位置与速度只由输入决定，不读系统时钟。4) AdvanceFrame 把帧号加一，并对每个飞行中抛射体推进一帧；每帧按 StepLength 分成子步，步数不超过 MaxStepsPerFrame，单帧推进距离取速度长度与子步预算的较小者，方向为速度单位向量。5) 每个子步检查经过线段与已登记目标圆是否相交；进入距离按该子步起点到交点的距离累加，同帧命中按进入距离从近到远排序，距离相同按目标标识升序稳定排序。6) 同一目标对同一抛射体只结算一次；命中后剩余穿透次数减一，减到零时转为已穿透耗尽并停止当帧后续子步，不得继续结算同帧剩余目标。7) 穿透次数大于零时继续飞行并保留剩余次数；未命中时只更新位置并保留已命中记录。8) 累计飞行距离达到 MaxRange 时落地：本帧推进距离截断到射程边界，边界上的目标仍按命中结算，之后转为已落地，不再参与后续帧。9) 帧号严格大于到期帧时抛射体转为已到期并停止推进；到期判定只读帧号，不读系统时钟；已落地或已到期的不产生新命中记录。10) 命中记录按帧号与进入距离稳定排序保存在抛射体上；Inspect 只读返回位置、剩余穿透次数、状态与命中记录；目标被移除后不再参与后续命中，但已有命中记录保留。11) Stats 统计目标数、活跃抛射体、已落地、已到期、已穿透耗尽、总命中数与帧数；AdvanceFrame 返回本帧新增命中，没有命中时返回空结果且不返回错误。12) 快照必须保留配置、当前帧、目标、全部抛射体的位置、速度、剩余穿透次数、状态与命中；恢复后帧号与位置从原值继续，已命中目标不得被再次结算；Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有内容不变。

硬约束：同帧命中按进入距离稳定排序，相同输入得到相同顺序（确定性/帧序）；每帧子步数、穿透目标数与活跃抛射体数受上限约束，超限失败关闭（上限/预算）；快照往来必须保留位置、速度与已命中目标（快照/恢复）。请交回同帧两个目标重叠时的命中记录顺序、穿透次数为一时的命中目标数，以及射程边界与目标重叠时的落地与命中结论。

## 运行方式

```bash
go test ./...
```
