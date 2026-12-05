# batch61-go-game-av-06

模块路径：`gsb/batch61-go-game-av-06`
包名：`task`
实现文件：`gain_ramp_scheduler.go`
用例目录：`tests/`

## 题面

音频总线推进增益自动化时出现三类异常：长度四的斜坡应在第四个样本到达目标，实际多停一个样本，接缝爆音；两条斜坡重叠时低优先级把高优先级整段盖住，曲线来回跳；斜坡从上一段增益中间起步时起点被重置，采样级连续性被破坏。需要在模块 gsb/batch61-go-game-av-06 的文件 gain_ramp_scheduler.go 中实现包名 task、核心类型 GainRampScheduler 的增益斜坡调度：块开启、事件调度、逐样本裁决、通道计划、整块提交、取消与快照恢复。

公开接口：NewGainRampScheduler(cfg RampConfig) *GainRampScheduler；Config() RampConfig；BeginBlock(blockID uint64, samples, channels int) error；Schedule(blockID uint64, events []GainEvent) error；Resolve(blockID uint64) (BlockPlan, error)；GainAt(blockID uint64, channel, sample int) (GainPoint, bool)；ChannelPlan(blockID uint64, channel int) (ChannelPlan, bool)；Commit(blockID uint64) (BlockResult, error)；LastCommitted() (BlockResult, bool)；Cancel(blockID uint64) error；Stats() RampStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：1) 块号为正且严格大于上一块，采样数与通道数为正，MaxEvents、MaxActiveRamps 与 MaxRampLength 为正，否则分别返回 ErrInvalidRequest、ErrBlockOrder 或 ErrInvalidConfig；开启新块替换未提交的当前块。2) 增益用毫增益整数，单位增益一千，目标只允许零到两千；事件标识为正且块内唯一，通道号在零到通道数减一之间，否则 ErrInvalidEvent。3) 斜坡长度为正且不超过 MaxRampLength，否则 ErrRampLength；起始非负且起始加长度不超过采样数，否则 ErrInvalidEvent；事件数超过 MaxEvents 返回 ErrEventBudget。4) 任一采样点覆盖的原始事件数超过 MaxActiveRamps 时整批拒绝并返回 ErrRampBudget，已有事件集不变；预算按调度区间统计，与优先级无关。5) Schedule 整批校验后一次性替换事件集，同一事件集重复调度结果相同且事件数不累加；出错不得留下部分事件。6) Resolve 按采样序号逐点裁决：最高优先级事件生效，优先级相同取标识较小者；被更高优先级首次盖过的斜坡在该点终止，之后不恢复；无事件覆盖时保持前一样本增益。7) 生效斜坡在起始样本取起始前一样本的实际增益，块内首个样本取单位增益；从起点到末样本线性逼近目标，偏移四舍五入，末样本恰好等于目标。8) 同一块重复 Resolve 返回同一计划，不重复计入统计；计划报告每通道首样本增益、末样本增益、生效斜坡数与终止斜坡数。9) GainAt 只接受已裁决块中合法通道与采样，返回该点增益、生效事件标识与是否保持；越界或未裁决返回 false；ChannelPlan 返回通道增益序列长度与终止事件列表。10) Commit 一次性提交整块计划并记录结果，同一块重复提交返回同一结果且不重复计数；提交后不再接受调度或取消，块号不回退。11) Cancel 关闭当前块且不产生结果，之后提交或再次取消返回 ErrBlockNotFound；取消不改变最后开启块号，也不覆盖上一份已提交结果。12) 快照必须保留配置、最后块号、当前块事件与裁决计划以及全部已提交块；恢复后可继续裁决与提交，块号不得回退；Restore 拒绝空载荷或无法识别载荷并返回 ErrBadSnapshot，现有记录不变。判定只读注入的块号、采样与事件参数，不读系统时钟或随机源。Stats 统计开启块、提交块、取消块、终止斜坡、最大重叠与最后提交块号。

硬约束：整批事件调度按块原子生效，任一事件非法或超预算不得留下部分事件（原子）；重复调度、重复裁决与重复提交结果相同且不重复计数（幂等/顺序）；事件总数、并发覆盖数与单条长度受上限约束，超限失败关闭（上限/预算）；快照往返保留块号、事件集、裁决计划与已提交结果（快照/恢复）。请交回长度四斜坡的四个样本增益、高优先级插入后低优先级斜坡的终止点，以及超预算时已有事件集是否不变。

## 运行方式

```bash
go test ./...
```
