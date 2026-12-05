# batch61-go-game-av-03

模块路径：`gsb/batch61-go-game-av-03`
包名：`task`
实现文件：`stabilization_window_planner.go`
用例目录：`tests/`

## 题面

防抖后的画面在长镜头尾部突然跳动，裁剪窗口在补偿量超过可移动余量时被放大，画面比例随之变化；连续越界帧把上一帧的越界量累加到下一帧，窗口越来越小；首尾帧的平滑值被复制首帧补窗，开头一段出现不自然的静止。需要在模块 gsb/batch61-go-game-av-03 的文件 stabilization_window_planner.go 中实现包名 task、核心类型 StabilizationWindowPlanner 的稳定窗口规划器：相机位移累积、平滑路径、逐帧窗口规划、边界收缩、帧锁定、统计与快照恢复。

公开接口：NewStabilizationWindowPlanner(cfg StabilizationConfig) *StabilizationWindowPlanner；Config() StabilizationConfig；LoadPath(samples []CameraSample) error；SmoothPath() ([]PathPoint, error)；PlanFrame(index int) (WindowPlan, error)；Window(index int) (WindowPlan, bool)；Stage(index int) string；LockedCount() int；PathLen() int；Stats() StabilizationStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

行为与边界：
1. 路径帧号必须从 0 开始连续递增，空路径、跳号或回退返回 ErrInvalidRequest；路径帧数超过 MaxPathFrames 返回 ErrPathBudget，且不替换已有路径。
2. 帧宽高、窗口宽高必须为正，窗口不得大于画面，平滑半径不得为负，否则 LoadPath 返回 ErrInvalidRequest。
3. 原始路径以首帧为原点，其后每帧累加本帧相机位移；位移为整数。
4. 平滑值取当前帧前后半径内实际存在帧的原始位置算术平均，序列首尾不足一个完整窗口时只使用可用帧，不复制首帧或补零。
5. SmoothPath 按帧号返回原始与平滑位置；路径未加载时返回 ErrNoPath。
6. PlanFrame 必须从 0 开始按帧号连续规划，跳号或回退返回 ErrFrameOrder，已规划帧返回 ErrFrameLocked。
7. 窗口中心等于画面基准中心加上平滑位置与原始位置之差；可移动余量等于画面与窗口尺寸之差的一半；窗口尺寸在规划时固定，锁定后只允许移动中心。
8. 补偿量超过可移动余量时，窗口中心贴到边界，补偿量收缩为余量本身，窗口宽高不变，状态记为边界收缩；窗口左边界不得小于零，右边界不得大于画面宽度。
9. 补偿量恰好等于可移动余量时，窗口中心贴边但尺寸不变，仍算有效画面内位置，不触发缩小。
10. 每帧规划后即锁定，窗口查询返回锁定结果，阶段查询返回锁定或边界收缩状态；连续越界帧各自独立收缩，不把上一帧的越界量带入下一帧。
11. 统计返回路径帧数、平滑帧数、已规划帧数、边界收缩帧数与锁定帧数。
12. 快照必须包含原始路径、平滑结果与全部锁定窗口；恢复后继续规划下一帧必须与快照前一致，无法识别的载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一帧的并发规划只能有一个成功，窗口只能锁定一次（并发/原子）；路径帧数受 MaxPathFrames 限制，超限必须拒绝且不改动已有路径（上限/预算）；原始路径、平滑结果与锁定窗口必须随快照往返，恢复后不得重新规划已锁定帧（快照/恢复）；平滑、边界收缩与锁定只由帧号与位移决定，相同输入必须得到相同的窗口中心与尺寸（确定性/帧序）。

请交回一帧未越界、一帧越界时的窗口中心与尺寸，以及连续越界帧被收缩后的可移动余量使用情况。

## 运行方式

```bash
go test ./...
```
