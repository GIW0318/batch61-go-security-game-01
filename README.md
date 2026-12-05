# batch61-go-game-av-05

模块路径：`gsb/batch61-go-game-av-05`
包名：`task`
实现文件：`seamless_loop_builder.go`
用例目录：`tests/`

## 题面

循环音乐在接缝处出现爆音，尾段不足一个淡化长度时被补了静音；循环次数为零仍然生成了循环体；封口后的循环点被重新构建覆盖，旧结果无法追溯。需要在模块 gsb/batch61-go-game-av-05 的文件 seamless_loop_builder.go 中实现包名 task、核心类型 SeamlessLoopBuilder 的无缝循环构建器：请求校验、请求号顺序、循环点与淡化长度计算、等功率重叠混音、封口、作废、统计与快照恢复。

公开接口：NewSeamlessLoopBuilder(cfg LoopConfig) *SeamlessLoopBuilder；Config() LoopConfig；Begin(req LoopRequest) error；Seal() (LoopResult, error)；Output() (LoopResult, bool)；Invalidate() error；RequestID() int；State() string；Stats() LoopStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

行为与边界：
1. 请求号必须严格大于上一次已封口或已作废的请求号；重复或更小的请求号返回 ErrRequestReused。
2. 样本不得为空且不得超过 MaxSamples；循环起点、终点必须落在样本范围内且起点小于终点；淡化长度不得为负或超过 MaxFade；循环次数不得为负或超过 MaxLoops；违反任一项返回 ErrInvalidRequest。
3. 淡化长度为零时权重表可为空或只含一个零值；淡化长度为正时，权重表长度必须等于淡化长度加一，首个权重为零、末个权重为正且整体不递减。
4. 构建状态只能从“未构建”“已封口”或“作废”进入“构建中”；构建中再次 Begin 返回 ErrBuildActive，Seal 只能从“构建中”调用，否则返回 ErrNotBuilding。
5. 实际淡化长度取请求淡化长度与循环体长度一半中的较小值；循环体长度小于两倍淡化长度时缩短淡化，不补静音。
6. 首段输出样本从 0 到循环起点，循环次数为零时只输出首段，不生成循环体。
7. 第一轮循环输出完整循环体，尾部与实际淡化长度等长的样本与循环体头部按权重表混合；其后每轮跳过已被上一轮淡化覆盖的头部样本，再输出尾部与头部的重叠区。
8. 重叠区按等功率权重表加权：头部权重由小到大，尾部权重由大到小，最后一个重叠样本取满值头部权重；混音结果按整数样本保存，相同请求必须得到相同输出。
9. 循环体长度恰好等于两倍淡化长度时，尾段与头部的重叠只发生一轮，不额外补静音，也不重复尾段。
10. 封口后循环点、淡化长度与输出样本不可修改，重复 Seal 返回 ErrNotBuilding；Output 只返回已封口结果，返回的样本是副本。
11. Invalidate 只能作用于“构建中”或“已封口”状态，之后状态变为“作废”，旧结果不可再取；重建必须使用更大的请求号，作废后再次 Invalidate 返回 ErrInvalidState。
12. 快照必须包含当前请求、已封口结果、状态、上一次请求号与统计；恢复后 Output 与继续 Begin 的行为必须与快照前一致，无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：请求号只能单调前进，封口只能发生一次，重复封口或回退必须失败关闭（幂等/顺序）；样本数、循环次数与淡化长度都受上限约束，超限必须拒绝（上限/预算）；请求、封口结果、状态与请求号必须随快照往返，恢复后不得重新打开已封口结果（快照/恢复）；输出长度、重叠区权重与样本值只由请求与权重表决定，相同请求必须得到相同输出（确定性）。

请交回首段加一轮循环的实际输出长度、重叠区首尾样本与封口后再次构建被拒绝的请求号。

## 运行方式

```bash
go test ./...
```
