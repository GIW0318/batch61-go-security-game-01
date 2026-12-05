# batch61-go-game-dev-11

模块路径：`gsb/batch61-go-game-dev-11`
包名：`task`
实现文件：`logic_circuit_solver.go`
用例目录：`tests/`

## 题面

同一段对局回放被两次打开时，同一张逻辑电路却给出了不同的门输出；带有反馈环路的电路在帧与帧之间来回翻转，却始终没有被标记；求值预算用尽后，剩余门的输出又被悄悄改写。回放端因此无法判断某一帧的电路到底处于稳定、振荡还是尚未算完的状态。范围是 `gsb/batch61-go-game-dev-11` 的 `logic_circuit_solver.go`，包名 `task`，核心类型 `LogicCircuitSolver`，负责门与连线的登记、外部输入、逐帧求值、振荡隔离与状态快照。

公开接口：NewLogicCircuitSolver(cfg CircuitConfig) *LogicCircuitSolver；Config() CircuitConfig；AddGate(spec GateSpec) error；RemoveGate(id int) error；SetInput(id int, value bool) error；Step() (FrameReport, error)；Output(id int) (bool, bool)；Stable() bool；Oscillating() []int；Reset()；Stats() CircuitStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 门编号必须为正整数，重复编号返回 ErrGateExists；层号不得为负；外部输入门必须位于第 0 层且没有任何输入连线，否则返回 ErrInvalidGateSpec。
2. 非门恰好一个输入，与门、或门、异或门至少一个输入；输入可以引用已存在的门，也允许引用自身形成自环，其他不存在的输入返回 ErrGateNotFound。
3. 外部输入门只能通过 SetInput 改写；对逻辑门调用返回 ErrNotInputGate，未知编号返回 ErrGateNotFound；同一帧内多次改写同一输入只以最后一次的值为准，不累计翻转次数。
4. Step 每调用一次推进一帧；门按层号升序求值，同层按编号升序，外部输入不计入 Evaluated；读取较低层输入时使用本帧值，读取同层或更高层输入时使用本轮开始时的值。
5. 帧内最多执行 MaxRoundsPerFrame 轮传播；连续两帧全部门输出不变才判为稳定，稳定后不再求值，直到外部输入被改写。
6. 达到轮次上限仍在变化的门被标记为振荡并从后续求值中隔离，隔离门保持上一帧输出；Oscillating 返回升序编号，存在振荡门时 Stable 恒为 false。
7. 单帧实际求值的逻辑门数量受 MaxEvaluationsPerFrame 限制；预算耗尽时本帧标记 Truncated，未求值的门保持原输出，且不得因此把环路标记为振荡。
8. 被隔离的门在任意外部输入改写或 RemoveGate 成功后解除隔离并重新参与求值；仅推进帧不会解除隔离。
9. RemoveGate 只能移除没有被其他门引用的门；仍被引用返回 ErrGateInUse，未知编号返回 ErrGateNotFound。
10. Reset 清空帧号、输出、外部输入值、稳定计数和振荡标记，但保留门结构与连线。
11. 快照必须保留门编号、种类、层号、连线、外部输入值、当前输出、帧号、稳定计数和振荡标记；恢复后从原帧号继续，下一次 Step 不得从头开始；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变。

硬约束：确定性/帧序（层号与编号决定求值顺序，同一帧不得因调用顺序改变结果）；上限/预算（单帧求值门数与传播轮次都有上限，超限只中止本帧剩余求值，不改变门结构）；快照/恢复（帧号、稳定计数与振荡标记必须随快照往返）。

请交回自环振荡门在隔离前后的输出对照、求值预算耗尽那一帧的已求值门数与中止标记，以及快照恢复后继续推进两帧的门输出差异。

## 运行方式

```bash
go test ./...
```
