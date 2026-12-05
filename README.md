# batch61-go-game-render-06

模块路径：`gsb/batch61-go-game-render-06`
包名：`task`
实现文件：`auto_exposure_meter.go`
用例目录：`tests/`

## 题面

自动测光开启后，夜间室内与白天户外的切换出现明显问题：画面从暗处转向亮处时曝光会瞬间跳到最大值，回到暗处后又迟迟不回落；同一段帧序列在两台机器上跑出的曝光值也不一致，回放录像里能看到亮度像台阶一样一档一档地抖动。更严重的是，测光被临时冻结后直方图仍在录入，但解冻时把冻结期间的样本继续当作当前帧的累积，导致解冻首帧的曝光偏离场景。需要在模块 `gsb/batch61-go-game-render-06` 的文件 `auto_exposure_meter.go` 中实现包名 `task`、核心类型 `AutoExposureMeter` 的逐帧测光与曝光适应：按固定桶统计亮度，按目标分位求曝光目标，并让实际曝光在上下限内按固定步长靠近目标。

公开接口：NewAutoExposureMeter(cfg ExposureConfig) *AutoExposureMeter；Config() ExposureConfig；State() MeterState；Exposure() float64；Target() float64；BeginFrame(frameID uint64, sceneCut bool) error；AddSample(luma float64) error；EndFrame() (FrameResult, error)；Freeze() error；Unfreeze() error；Histogram() []int；Stats() MeterStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 每帧先 BeginFrame 登记逻辑帧号；帧号必须严格递增，重复登记当前帧返回 ErrFrameOpen，回退帧号返回 ErrFrameOutOfOrder；未开帧调用 AddSample 或 EndFrame 返回 ErrNoFrame。
2. 亮度样本必须落在闭区间 [0,1]，越界返回 ErrLumaOutOfRange 且不计数；合法样本按桶数等宽落入直方图，亮度 1.0 归入最后一个桶。
3. 单帧样本数受 MaxSamplesPerFrame 限制；超过上限返回 ErrSampleBudget 且不写入直方图，上限非正表示不限制。
4. EndFrame 用本帧直方图求目标：目标分位乘本帧总数得到门槛，从低桶累加，第一个累计数达到门槛的桶为目标桶，目标曝光等于参考亮度除以该桶中心亮度；本帧直方图所有桶计数为零时，曝光与目标保持上一帧值，不把空直方图当作零曝光。
5. 实际曝光每帧最多变化 StepPerFrame；与目标差距不超过步长时直接落到目标，否则只走一个步长。
6. 目标曝光超过 MaxExposure 或低于 MinExposure 时按边界夹取，实际曝光不得越界；被夹取后的曝光作为下一帧的起点，目标回落时按步长下降，不一次性补跳。
7. 场景切换帧（BeginFrame 的场景切换标记为真）不做逐帧爬升，直接落到夹取后的目标，结果标记为场景切换。
8. 冻结只让直方图继续累积，曝光与目标保持不变；解冻后清空当前帧已累积的样本，并从当前帧重新累积。
9. 目标与曝光差距不超过 StableEpsilon 时状态转为已稳定，否则回到测光中；首次测光前为未测光。
10. Histogram 返回上一完成帧的直方图副本，调用方修改不影响内部状态；Stats 返回完成帧数、样本总数、场景切换数、冻结次数与步进次数。
11. 快照必须保留曝光、目标、状态、上一帧号、直方图与计数器；恢复后帧号必须从原值继续递增，快照不合法返回 ErrBadSnapshot 且现有状态不变。

硬约束：帧号顺序与桶映射必须确定，同一帧序列在任何机器上得到相同结果；每帧样本数与曝光上下限都属于预算边界，超限必须失败关闭；冻结、解冻与快照恢复必须原子完成，并发采样与冻结交错时不得出现半更新状态。

请交回跨场景切换的曝光阶梯记录、冻结前后的直方图差异，以及帧号回退被拒绝的次数。

## 运行方式

```bash
go test ./...
```
