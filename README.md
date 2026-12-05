# batch61-go-safety-sys-03

模块路径：`gsb/batch61-go-safety-sys-03`
包名：`task`
实现文件：`unix_peer_cred_guard.go`
用例目录：`tests/`

## 题面

一条 Unix 域连接建立后，发送方更换了用户标识，后续消息里的描述符仍按新身份被放行；同一条消息中重复出现的描述符被拆成两次接收；超过条数上限的消息还把前面的描述符先收下再报错。对端凭据、描述符集合与消息提交没有绑定在同一次裁决里，需要在模块 gsb/batch61-go-safety-sys-03 的文件 unix_peer_cred_guard.go 中实现包名 task、核心类型 UnixPeerCredGuard 的连接凭据与描述符准入。

公开接口：NewUnixPeerCredGuard(cfg GuardConfig) *UnixPeerCredGuard；Config() GuardConfig；SetNow(now time.Time)；Connect(connID string, peer PeerCred) error；CloseConnection(connID string) error；Send(connID string, payload []byte, descs []Descriptor) (Receipt, error)；Receive(connID string) (Message, bool)；PeerSnapshot(connID string) (PeerCred, bool)；Pending(connID string) int；Stats() GuardStats；AuditLog() []AuditEvent；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. Connect 要求连接标识非空、用户组与进程标识合法；用户标识必须在允许集合内，空集合表示拒绝全部连接；重复连接返回 ErrConnExists。
2. 连接建立时固定用户、组与进程标识快照，快照随连接保存且不随发送方后续身份变化刷新，在连接存活期内保持不变；PeerSnapshot 返回副本；进程标识被复用后再次连接会得到新的快照与归属；关闭未知连接返回 ErrConnNotFound。
3. Send 在连接不存在或已关闭时返回 ErrConnNotFound；载荷字节超限返回 ErrMessageTooLarge；被拒消息不占序号、不进入待处理序列。
4. 单条消息描述符数超过上限返回 ErrTooManyDescriptors；整条消息拒绝，不能先接收一部分。
5. 每个描述符要求编号非负、种类在允许集合内、归属用户与连接快照一致；种类允许集合为空时拒绝全部描述符；任一项不符返回 ErrDescriptorDenied，整组拒绝。
6. 同一消息中重复出现的描述符视为整组无效并拒绝，不保留任何描述符。
7. 通过校验的消息把载荷与描述符作为一组原子入队；序号只发给被接受的消息并从 1 递增；待处理消息数达到上限返回 ErrBufferFull。
8. Receive 按先进先出返回最旧消息，返回载荷与描述符副本，缓冲区为空或连接不存在时返回 false。
9. CloseConnection 丢弃该连接的待处理消息与描述符集合，连接数归零，丢弃的消息不计入接受或拒绝；关闭后可用同一标识重新建立连接并重新固定快照。
10. 快照保留连接与凭据快照、待处理消息、下一序号、计数与审计；恢复后的计数器从原值继续累加而不是归零；恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变。
11. 并发发送必须严格受待处理上限约束，成功与拒绝计数可复核；审计事件按发生顺序编号，时间取自模块时钟，统计返回连接数、接受数、拒绝数、待处理数与已接收描述符数。

硬约束：载荷与描述符必须整组提交，任何一项不通过都不得产生部分接收（并发/原子）；连接凭据快照、待处理消息与序号必须随快照完整往返，恢复失败不得破坏现有状态（快照/恢复）；每条消息的描述符数、字节数与待处理消息数由配置封顶，非正上限表示不限制（上限/预算）；序号只随被接受消息单调递增，接收顺序固定为先进先出（确定性/顺序）。

请交回凭据快照在身份变化后的裁决、一条超限描述符消息的接收计数，以及快照往返后待处理消息的序号。

## 运行方式

```bash
go test ./...
```
