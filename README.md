# batch61-go-game-dev-01

模块路径：`gsb/batch61-go-game-dev-01`
包名：`task`
实现文件：`dialogue_branch_registry.go`
用例目录：`tests/`

## 题面

剧情对话在互斥分支之间反复进入后，分支效果被结算了两次：同一互斥组里的两个入口在相邻两帧都生效，原本只应走一条线的剧情同时点亮两条；已封闭节点被重访时又触发了一次分支效果；读取存档后同组锁定消失，另一条入口重新变成可进入。玩家看到的剧情摘要与实际走过的节点对不上，分支计数也随重访不断增长。需要在模块 gsb/batch61-go-game-dev-01 的文件 dialogue_branch_registry.go 中实现包名 task、核心类型 DialogueBranchRegistry 的对话分支登记：段落与节点登记、按互斥组进入、一次性消费、只读重访、进入与摘要预算，以及快照恢复。

公开接口：NewDialogueBranchRegistry(cfg DialogueConfig) *DialogueBranchRegistry；Config() DialogueConfig；SetFrame(frame uint64)；Frame() uint64；CreateSegment(segmentID string) error；AddNode(segmentID, nodeID, groupID string, oneShot bool) error；Enter(requestID, segmentID, nodeID string) (EntryResult, error)；InspectNode(segmentID, nodeID string) (DialogueNode, bool)；Revisit(segmentID, nodeID string) (RevisitSummary, error)；SealSegment(segmentID string) error；Stats() DialogueStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：1) 段落标识为空或重复时分别返回 ErrInvalidRequest 与 ErrSegmentExists；节点标识为空返回 ErrInvalidRequest，段落不存在返回 ErrSegmentNotFound，同一段落内节点重复返回 ErrNodeExists。2) 节点登记时记录所属互斥组与一次性标记，初始为待进入；互斥组标识可以为空，表示不参与互斥。3) 进入时请求号、段落标识或节点标识为空返回 ErrInvalidRequest；段落或节点不存在分别返回 ErrSegmentNotFound 与 ErrNodeNotFound；同一请求号只结算一次，重复提交返回首次结果的节点状态与计数，把重放标记置为真、应用标记置为假，不重复消费也不增加摘要。4) 进入待进入节点即消费该节点，节点转为已消费，段落已进入数加一；一次性节点属于非空互斥组时，同组其余待进入节点全部转为已锁定。5) 对已锁定节点再次进入必须返回 ErrNodeLocked，不得改为消费或摘要；对已消费节点再次进入按只读摘要处理，不增加段落已进入数。6) 段落已进入数受 MaxEntriesPerSegment 限制，达到上限后新的消费返回 ErrEntryBudget 且不改变节点状态；非正上限表示不限制。7) Revisit 只对已消费或已锁定节点给出只读摘要，摘要记录节点状态与该节点被进入次数，不产生新的分支效果；待进入节点重访返回 ErrNodePending。8) 只读摘要条数受 MaxSummariesPerSegment 限制，达到上限返回 ErrSummaryBudget；摘要预算与进入预算分别计数，互不占用。9) 同一帧内多个进入请求按到达顺序逐条裁决；帧号只由 SetFrame 推进，不读系统时钟，同一输入顺序在任何帧号下得到相同状态。10) SealSegment 将段落标记为已封闭，之后对仍待进入的节点发起进入返回 ErrSegmentSealed，已消费节点的只读摘要仍然可用；重复封闭视为成功，未知段落返回 ErrSegmentNotFound。11) Stats 统计段落数、节点数、待进入、已消费、已锁定、已进入总数与摘要总数；InspectNode 只读返回节点当前状态与被进入次数。12) 快照必须保留配置、当前帧、段落、节点状态、互斥组锁定、已进入数、摘要数与请求号记录；恢复后已锁定节点不得重新变为待进入，重复请求号仍只返回首次结果；Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有内容不变。

硬约束：互斥组内只能有一个节点被消费，同帧到达的两个入口按到达序裁决且只有一个生效（并发/原子）；快照往返必须保留锁定与已消费状态（快照/恢复）；进入数与摘要数分别受上限约束，超限失败关闭（上限/预算）；帧号与请求号共同保证同一输入顺序得到相同结果（确定性/帧序）。请交回互斥组两个入口先后进入后的节点状态、重访已封闭节点前后的进入计数，以及快照恢复后同组另一入口的进入结论。

## 运行方式

```bash
go test ./...
```
