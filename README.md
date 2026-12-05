# batch61-go-game-av-02

模块路径：`gsb/batch61-go-game-av-02`
包名：`task`
实现文件：`temporal_denoise_planner.go`
用例目录：`tests/`

## 题面

时域降噪在静止镜头里把上一帧的残影越叠越重，快速运动的块却几乎不参考历史，画面出现拖尾；分辨率切换后旧历史被拉伸到新尺寸，整帧出现块状错位；一帧块数超过预算时，后半帧没有按时提交，同一帧里前后块使用了不同的历史帧数。需要在模块 gsb/batch61-go-game-av-02 的文件 temporal_denoise_planner.go 中实现包名 task、核心类型 TemporalDenoisePlanner 的降噪规划器：逐帧提交、分块运动掩码、历史混合、整帧重置、场景切换标记、块预算、统计与快照恢复。

公开接口：NewTemporalDenoisePlanner(cfg DenoiseConfig) *TemporalDenoisePlanner；Config() DenoiseConfig；SubmitFrame(frame Frame) (FrameResult, error)；Reset() error；MarkSceneCut() error；PendingReset() string；HistoryFrames() int；BlockHistory(row, col int) (HistoryBlock, bool)；Stats() DenoiseStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

行为与边界：
1. 帧号必须从 0 开始连续递增，跳号或重复返回 ErrFrameOrder，历史与统计不变。
2. 每帧的列数、行数必须为正，块数必须等于列数乘行数，每块样本数必须等于 BlockPixels，运动量不得为负，否则返回 ErrInvalidRequest。
3. 单帧块数超过 MaxBlocks 返回 ErrBlockBudget，整帧不提交、历史不变。
4. 没有历史时，输出样本等于当前帧样本，当前帧成为新历史，历史帧数记为 1。
5. 有历史时，运动量小于 StaticThreshold 的块按静止比例混合，等于或大于阈值的块按运动比例混合；混合后的样本写入新历史。
6. 历史帧的列数或行数与当前帧不同时，整帧丢弃历史，输出等于当前帧，不对旧历史做缩放。
7. 混合比例取配置中的静止分子与运动分子，分母固定为 WeightDen；结果按整数样本保存，同一输入必须得到同一输出。
8. 每帧最多提交 MaxBlendBlocks 个块，按行优先顺序处理；超出预算的块原样输出并标记为未提交，不更新其历史。
9. 未提交块保留原有历史样本与累积帧数，下一帧仍可继续使用；统计中的未提交块数按帧累加。
10. 普通重置清空历史，下一帧以当前帧建立新历史；场景切换标记也清空历史，但场景切换帧本身不写入历史，随后一帧仍从零开始累积。
11. Reset 与 MarkSceneCut 只影响下一帧，重复调用时以最后一次为准；待生效标记在下一帧成功提交后清空，提交失败时保留。BlockHistory 只在存在历史且行列有效时返回值；HistoryFrames 在普通重置帧提交后为 1，在场景切换帧提交后仍为 0。
12. 快照必须包含历史样本、历史帧数、下一帧号、待生效重置标记与统计；恢复后混合结果必须与快照前一致，无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一帧号的并发提交只能有一个成功，历史只能提交一次（并发/原子）；历史样本与重置标记必须随快照往返，恢复后不得把场景切换当成普通重置（快照/恢复）；单帧块数与混合块数都受预算限制，超限必须失败关闭或按顺序延后（上限/预算）；帧号、块顺序与混合比例固定，相同输入必须得到相同输出（确定性/帧序）。

请交回静止块与运动块混合后的样本、超出块混合预算时被延后的块位置，以及场景切换前后 HistoryFrames 的变化。

## 运行方式

```bash
go test ./...
```
