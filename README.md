# batch61-go-game-render-09

模块路径：`gsb/batch61-go-game-render-09`
包名：`task`
实现文件：`trail_ribbon_builder.go`
用例目录：`tests/`

## 题面

武器挥砍的拖尾在高速移动时出现断裂：相邻两帧的锚点距离只有一点几像素时仍然被追加，网格里多出大量零长度段；角色急停后拖尾不收束，宽度一直保持最大值；锚点达到上限后，最旧的锚点没有被淘汰，新的采样反而被丢弃，拖尾像被剪断一样突然消失。另一个现象是收束中的拖尾仍能接受采样，锚点表在消失之后又长出一条新带。采样频率抬高后，同一帧内还会写入远超预期的锚点，网格顶点数在几帧内翻了数倍；收束阶段的宽度曲线也出现过突然回弹，带面像被重新撑开，近景下拖尾边缘还会出现细长的自交三角形。需要在模块 `gsb/batch61-go-game-render-09` 的文件 `trail_ribbon_builder.go` 中实现包名 `task`、核心类型 `TrailRibbonBuilder` 的拖尾锚点采样与带状网格构建。

公开接口：NewTrailRibbonBuilder(cfg TrailConfig) *TrailRibbonBuilder；Config() TrailConfig；BeginFrame(frameID uint64) error；EndFrame() error；Spawn(trailID string, x, y float64) error；Sample(trailID string, x, y float64) (SampleResult, error)；Collect(trailID string) error；Finish(trailID string) error；Remove(trailID string) error；Anchors(trailID string) ([]Anchor, bool)；AnchorCount(trailID string) int；State(trailID string) (TrailState, bool)；Ribbon(trailID string) (RibbonMesh, error)；Stats() TrailStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 拖尾只在实际打开的逻辑帧内接受采样；Spawn 与 Sample 在未开帧时返回 ErrNoFrame，帧号必须严格递增，重复打开返回 ErrFrameOpen，回退返回 ErrFrameOutOfOrder。
2. Spawn 要求标识非空，重复标识返回 ErrTrailExists；新拖尾以当前位置作为第一个锚点并进入采样中状态。
3. Sample 每次从最后一个锚点计算距离；距离小于 MinSpacing 时跳过并计入跳过数，达到或超过才追加锚点。
4. 每个拖尾的锚点数受 MaxAnchors 限制；追加后超出上限时从最旧锚点开始淘汰，淘汰数写入采样结果。
5. 每帧 Sample 调用次数受 MaxSamplesPerFrame 限制；超过上限返回 ErrSampleBudget 且不追加锚点。
6. 帧推进时逐个锚点计算存活期；存活期小于等于零的锚点被移除并计入过期数，过期只发生在 BeginFrame，不在 Sample 内部触发。
7. Collect 只把采样中的拖尾转入收束中；收束中拒绝新的采样请求，宽度继续按剩余存活期收缩，Finish 后进入已消失并清空锚点表。
8. 对不存在的拖尾调用 Sample、Collect、Finish、Ribbon 返回 ErrTrailNotFound；对已消失的拖尾返回 ErrTrailGone；Remove 直接删除拖尾及锚点。
9. Ribbon 按相邻锚点生成四边形，宽度等于基础宽度乘剩余存活期比例；相邻锚点坐标重合的线段不生成四边形。
10. Anchors 返回锚点副本，调用方修改不影响内部锚点；AnchorCount 与 State 分别返回数量与状态。
11. 快照必须保留拖尾状态、锚点、帧号与统计；恢复后帧号继续递增，非法快照返回 ErrBadSnapshot 且现有拖尾与锚点不变。

硬约束：锚点上限、每帧采样上限与存活期必须失败关闭，超过上限时先淘汰最旧锚点而不是丢弃新采样；帧推进、过期与宽度收缩必须确定，同一输入序列在任意机器上得到相同的锚点表与四边形；收束、消失与快照恢复必须原子生效，不能留下半个锚点表。

请交回锚点间距被跳过的次数、锚点上限触发淘汰的序列，以及收束前后宽度比例的变化。

## 运行方式

```bash
go test ./...
```
