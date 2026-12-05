# batch61-go-game-av-04

模块路径：`gsb/batch61-go-game-av-04`
包名：`task`
实现文件：`pulldown_cadence_mapper.go`
用例目录：`tests/`

## 题面

24 帧素材转 30 帧输出时，段切换后节奏被重置，重复帧落在错误位置；反向查询把不存在的输出帧也映射回源帧；重复帧的时间戳被改写，同一源帧的两次输出出现了两个时间。需要在模块 gsb/batch61-go-game-av-04 的文件 pulldown_cadence_mapper.go 中实现包名 task、核心类型 PulldownCadenceMapper 的节奏映射器：段登记、源帧序列校验、五位节奏推进、重复帧标记、反向查询、统计与快照恢复。

公开接口：NewPulldownCadenceMapper(cfg CadenceConfig) *PulldownCadenceMapper；Config() CadenceConfig；BeginSegment(segmentID string, sources []SourceFrame) error；PlanOutput(outputIndex int) (OutputPlan, error)；EndSegment() (SegmentSummary, error)；Reverse(outputIndex int) (OutputPlan, bool)；Phase() int；OutputCount() int；Stats() CadenceStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

行为与边界：
1. 段标识必须非空且不得重复使用；源帧列表不得为空，单段源帧数超过 MaxSourcesPerSegment 返回 ErrSourceBudget，总段数超过 MaxSegments 返回 ErrSegmentBudget。
2. 源帧编号必须从 0 开始全局连续递增，跨段也不重置；跳号或回退返回 ErrInvalidRequest，且不消耗段标识。
3. 同一时刻只能有一个活动段；已有活动段时再次登记返回 ErrSegmentActive，必须先结束当前段；结束段不会释放或回退已经登记的源帧编号。
4. 五位节奏中，第 1、2、4、5 位各消耗一个新源帧，第 3 位重复第 2 位的源帧；每五位消耗四个源帧。
5. 重复输出必须保留源帧编号与原时间戳，只把重复标记置为真，不推进源帧游标，也不改写时间戳。
6. 节奏相位在 0 到 4 之间循环；段边界只保留相位，不重置节奏，下一段从下一个位置继续。
7. 段边界恰好落在第 4 位时，下一段首帧从第 5 位继续，不回到第 1 位。
8. PlanOutput 只接受等于下一个待产出帧号的输出帧号；更小的帧号返回 ErrOutputOrder，更大的返回 ErrOutputGap，两种情况都不改变相位、映射表与统计。
9. 没有活动段时 PlanOutput 返回 ErrNoSegment；活动段源帧耗尽时返回 ErrSourceExhausted，相位与已产出映射保持不变。
10. 单段不足一个完整五位节奏时，只产出当前相位能对应的输出帧，不补足到五位，也不跨段猜测缺失源帧；结束该段后相位保持不变，下一段按同一相位继续推进。
11. EndSegment 返回该段源帧数、输出帧数、首尾输出帧号与首尾相位；Reverse 只返回已经产出的输出帧映射，未产出或越界帧号返回 false。
12. 快照必须包含相位、下一个输出帧号、下一个源帧号、活动段与全部已产出映射；恢复后继续 PlanOutput 必须得到相同结果，无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：相位只由已产出帧数与段边界决定，相同源帧序列必须得到相同的输出帧号、源帧号与重复标记（确定性/帧序）；输出帧号只能前进，重复请求或回退必须失败关闭且不推进相位（幂等/顺序）；相位、源帧游标、活动段与已产出映射必须随快照往返，恢复后不得重新产出旧帧（快照/恢复）；单段源帧数与总段数都设有上限，超限必须拒绝（上限/预算）。

请交回一个完整五位节奏的源帧与输出帧对应表、重复帧的时间戳，以及跨段继续时的相位与源帧编号。

## 运行方式

```bash
go test ./...
```
