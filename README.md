# batch61-go-safety-other-02

模块路径：`gsb/batch61-go-safety-other-02`
包名：`task`
实现文件：`fd_pass_rights_arbiter.go`
用例目录：`tests/`

## 题面

本机服务把已打开的描述符转交给工作进程后出现反常：只读句柄被连同写权限一起递出，接收方拿到的权限超过发送方持有；接收方能力里没有的权限位仍出现在接收结果中；发送方关闭与接收方接手交错时，失效句柄还能被再次接手；句柄编号重新打开后，旧引用又作用到新句柄上。模块 gsb/batch61-go-safety-other-02 的文件 fd_pass_rights_arbiter.go 需要实现包名 task、核心类型 FdPassRightsArbiter，负责进程能力、句柄代际、通道策略、传递挂起与接收、权限收窄、关闭撤销与快照。

公开接口：NewFdPassRightsArbiter(cfg ArbiterConfig) *FdPassRightsArbiter；Config() ArbiterConfig；RegisterPeer(peerID string, caps Rights) error；PeerState(peerID string) (Peer, bool)；OpenHandle(peerID, handleID string, rights Rights) (HandleRef, error)；CloseHandle(ref HandleRef) error；HandleState(ref HandleRef) (Handle, error)；Duplicate(ref HandleRef, handleID string, rights Rights) (HandleRef, error)；OpenChannel(from, to string, policy Rights) error；ChannelState(from, to string) (Channel, bool)；Offer(req OfferRequest) (Handoff, error)；Accept(handoffID, handleID string) (Receipt, error)；Decline(handoffID string) error；HandoffState(handoffID string) (Handoff, bool)；Stats() ArbiterStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1) 进程标识非空、能力位非零；重复登记返回 ErrPeerExists；进程数达到 MaxPeers 返回 ErrPeerLimit；非正上限不限制。
2) 开启要求进程存在、标识与权限非空；超出进程能力返回 ErrRightsEscalation；同标识已打开返回 ErrHandleExists；打开数达到 MaxHandlesPerPeer 返回 ErrHandleLimit；新句柄代际从一、层级为零。
3) 关闭按代际判定：不符返回 ErrStaleGeneration，且不得关闭同标识新句柄；同一引用重复关闭视为成功。
4) 关闭使全部后代失效，并作废其上的挂起传递；关闭一个后代不影响同层其他句柄；失效句柄再次关闭视为成功。
5) 已关闭标识可重新开启，代际加一，旧引用的读取、关闭、复制与传递一律返回 ErrStaleGeneration；重新开启不增加打开数。
6) 复制要求源句柄可用且持有复制位，缺失返回 ErrDupDenied；超出源权限返回 ErrRightsEscalation；复制件自成一脉，关闭源句柄不影响它，也受打开数上限约束。
7) 通道按发送方与接收方有序登记，两者须已登记且不同，策略位非零；重复返回 ErrChannelExists；通道数达到 MaxChannels 返回 ErrChannelLimit；反向通道单独登记，策略只是上限。
8) 传递要求发送句柄可用且请求不超过其权限，超出返回 ErrRightsEscalation；缺少传递位返回 ErrPassDenied；有效权限取请求、通道策略与接收方能力的交集，为空返回 ErrRightsDenied。
9) 接收方打开数达到上限时返回 ErrHandleLimit，挂起保持原状，关闭一个后可再次接收；接收成功生成层级加一的子句柄，权限等于有效权限；超出 MaxLineageDepth 在挂起时返回 ErrLineageDepth。
10) 同一发送句柄对同一接收方只保留一条记录：重复提交相同请求返回原记录且不新增挂起，权限不同返回 ErrHandoffConflict；同一挂起重复接收返回原回执，不重复生成子句柄。
11) 拒绝只对挂起生效，重复拒绝视为成功，已接收或已作废的记录拒绝返回 ErrHandoffClosed；接收已拒绝或已作废记录同样返回 ErrHandoffClosed；发送方挂起数达到 MaxPendingPerPeer 返回 ErrPendingLimit。
12) 统计返回进程、通道、打开句柄、各状态传递与失效句柄数，各状态之和等于传递总数；快照保留能力、通道策略、代际与父子关系、传递记录与计数，恢复不接受空或无法识别载荷，返回 ErrBadSnapshot 且状态不变。

硬约束：关闭、接收与作废在同一临界区判定，并发接收同一挂起只生成一个子句柄且回执一致，关闭与接收交错后不得留下可用子句柄（并发/原子）；代际、失效状态、父子关系与回执随快照往返，恢复后旧引用仍判过期（快照/恢复）；进程、通道、打开句柄、挂起与层级封顶，超限失败且不留半套（上限/预算）；关闭、拒绝与接收幂等，同一发送方对同一接收方只登记一条传递（幂等/顺序）。

请交回权限交集后的实际权限、关闭与接收交错后的句柄状态，以及并发接收同一挂起时的成功计数与回执一致性。

## 运行方式

```bash
go test ./...
```
