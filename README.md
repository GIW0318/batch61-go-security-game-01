# batch61-go-game-dev-13

模块路径：`gsb/batch61-go-game-dev-13`
包名：`task`
实现文件：`conveyor_belt_scheduler.go`
用例目录：`tests/`

## 题面

两条支线在同一个合流口同时送来物品时，皮带有时把两件物品叠在同一格，有时又让支线乙连续放行两次；主线末端停转后，上游仍在接收新物品，已经挤在段口的物品甚至越过了阻塞段。范围是 `gsb/batch61-go-game-dev-13` 的 `conveyor_belt_scheduler.go`，包名 `task`，核心类型 `ConveyorBeltScheduler`，负责合流相位、支线候入、逐帧推进、段承载上限、堵塞背压与状态快照。

公开接口：NewConveyorBeltScheduler(cfg BeltConfig) *ConveyorBeltScheduler；Config() BeltConfig；AddSegment() (int, error)；Enqueue(branch, itemID string) error；Advance() (FrameReport, error)；SetBlocked(segment int, blocked bool) error；Segment(index int) (BeltSegment, bool)；Items() []BeltItem；Delivered() []string；Phase() string；Stats() ConveyorStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 配置必须满足 MaxSegments、SegmentLimit、BranchLimit、MaxMovesPerFrame 为正，RecoveryFrames 不得为负，否则相关操作返回 ErrInvalidConfig；AddSegment 从 0 开始按序分配段号，超过 MaxSegments 返回 ErrSegmentLimit。
2. 支线编号只接受 A 与 B，物品编号必须非空，否则分别返回 ErrInvalidBranch 与 ErrInvalidItem；同一物品在候入区、皮带上或已送达中重复出现返回 ErrItemExists。
3. 每条支线各有独立的候入上限 BranchLimit，达到上限返回 ErrBranchFull；入口关闭时 Enqueue 返回 ErrEntryClosed，物品不得进入候入区。
4. 初始相位为 A，第一次 Advance 放行 A，之后每帧交替；只有与当前相位相同的支线最多放行一个物品，另一支线即使有物品也保持等待。
5. 物品在皮带上每帧最多前进一段；同一帧先处理下游段再处理上游段，已经前进过的物品不得在同帧再次前进；最后一段的物品离开皮带进入送达序列。
6. 每段承载物品数受 SegmentLimit 限制，目标段已满时上游物品留在原段；本帧移动次数受 MaxMovesPerFrame 限制，达到上限后剩余移动与入口放行都留到下一帧。
7. 支线 A 与支线 B 在同一帧都各有一个物品时，按当前相位先放行对应支线的物品，另一件保持等待，不得同一帧放行两件。
8. 任一段被标记堵塞时，本帧入口关闭且背压沿上游段回传：堵塞段内的物品不移动，上游物品不得进入堵塞段，入口不再接收新物品。
9. 堵塞解除后，入口仍需经过 RecoveryFrames 个帧才重新打开；在恢复期内的 Enqueue 一律返回 ErrEntryClosed。
10. 同一帧内多件物品跨段时，按从下游到上游的顺序结算；上游物品只能使用下游段结算后的空位，不得因为处理顺序不同而多走一段。
11. 快照必须保留每段的物品顺序与堵塞标记、两条支线的候入物品顺序、当前帧号、下一相位、恢复期剩余帧数与送达序列；恢复后从原帧号继续；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变。

硬约束：确定性/帧序（相位交替与逐段处理顺序固定，同一输入不得因调用顺序改变结果）；上限/预算（每段承载、每支线候入与单帧移动步数都有上限，超限只延后不丢件）；快照/恢复（段内顺序、相位与恢复期剩余帧数必须随快照往返）。

请交回两条支线各一件物品在同一帧等待时的放行结果、堵塞解除后入口重新打开所需的帧数，以及快照恢复后下一帧各段物品顺序的对照。

## 运行方式

```bash
go test ./...
```
