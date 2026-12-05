# batch61-go-game-dev-20

模块路径：`gsb/batch61-go-game-dev-20`
包名：`task`
实现文件：`boss_phase_supervisor.go`
用例目录：`tests/`

## 题面

首领血量跨过阶段阈值后没有进入转阶段锁，仍继续被扣到下一阶段；转阶段期间技能轮换没有重置，锁结束后仍从旧技能继续；一次高额伤害直接跨过两个阈值，阶段落点与预期不符，治疗与护盾的读数也跟着漂移。需要在模块 `gsb/batch61-go-game-dev-20` 的文件 `boss_phase_supervisor.go` 中实现包名 `task`、核心类型 `BossPhaseSupervisor` 的阶段监督：配置阶段与技能轮换、启动战斗、结算伤害、推进逻辑帧、处理转阶段锁与狂暴并提供快照恢复。

公开接口：NewBossPhaseSupervisor(cfg BossConfig) *BossPhaseSupervisor；Config() BossConfig；SetPhases(phases []BossPhase) error；Start(maxHP int) error；ApplyDamage(amount int, frame int64) (BossState, error)；Advance(frame int64) (BossState, error)；Current() BossState；PhaseSkills(phase int) ([]string, error)；Stats() BossStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 阶段按 Index 从 1 连续递增，第一阶段阈值固定为 100，后续阈值必须严格递减且落在 1 到 99 之间，否则返回 ErrInvalidRequest。
2. 每个阶段必须带非空技能列表，条目数不得超过 MaxSkillEntries；阶段号无效或违反任一条都返回 ErrInvalidRequest。
3. 战斗只能启动一次，最大生命必须为正；重复启动返回 ErrAlreadyStarted，未启动时结算伤害或推进帧都返回 ErrNotStarted。
4. 伤害值必须为正，帧号不得小于当前帧；非法伤害返回 ErrInvalidRequest，帧回退返回 ErrFrameOrder。
5. 伤害结算后按固定顺序裁决：生命归零先判击败，其次检查下一阶段阈值，最后检查狂暴帧；三者同帧到达时顺序不得交换。
6. 生命跨过下一阶段阈值时只进入下一个阶段，不得连续跳阶段；超出阈值的伤害先保留，待转阶段锁结束后再结算。
7. 进入转阶段锁时同时把技能轮换重置到新阶段首个技能；锁内不结算伤害，收到的伤害计入丢弃值。
8. 转阶段锁持续 LockFrames 帧，Advance 到达锁定结束帧时解除锁并按保留的溢出伤害继续判定；锁定结束帧本身不推进技能。
9. 锁结束后每个逻辑帧推进一个技能并按当前阶段技能列表循环；跨阶段时游标从新阶段首个技能重新开始。
10. 生命归零即使发生在转阶段锁内也必须优先判定击败，不得先完成阶段迁移。
11. 狂暴帧到达时置狂暴标记；狂暴与阶段迁移同帧到达时，先完成阶段迁移再置狂暴，已狂暴状态不得回退。
12. 快照必须保留构造配置、阶段表、当前阶段、生命、锁状态与结束帧、技能游标、狂暴与击败标记以及全部统计；恢复后不得重复结算已丢弃伤害，也不得把已击败首领恢复为可受伤。

硬约束：阈值判定必须在伤害结算之后按固定帧序执行；转阶段锁与技能轮换重置必须在同一次状态迁移中完成；单帧阶段迁移次数与技能条目数都受配置上限约束；并发伤害结算必须逐次累加、互不覆盖，每次调用各入账一次且结果确定。

请交回转阶段锁前后的技能、一次跨阈值伤害后的阶段落点、同一帧狂暴与阶段迁移的先后，以及恢复快照后锁结束时的生命与阶段。

## 运行方式

```bash
go test ./...
```
