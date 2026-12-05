# batch61-go-safety-net-06

模块路径：`gsb/batch61-go-safety-net-06`
包名：`task`
实现文件：`ssh_strict_kex.go`
用例目录：`tests/`

## 题面

一条长连接在完成密钥交换后，按严格模式约定的序号重置没有发生，后续报文的序号从旧值继续累加，对端把重组窗口判为错位并断开；同一实现对不支持严格扩展的对端又静默按普通模式继续，连接虽然建立，但严格模式标记始终没有出现在状态里，审计侧无法区分这条会话是严格模式还是弱化模式。需要在模块 `gsb/batch61-go-safety-net-06` 的文件 `ssh_strict_kex.go` 中实现包名 `task`、核心类型 `SshStrictKex` 的传输会话状态机，覆盖版本交换、算法协商、严格模式确认、换钥与序号记账。

公开接口：NewSshStrictKex(cfg StrictKexConfig) *SshStrictKex；Config() StrictKexConfig；StartVersion(local, peer string) error；Negotiate(local, peer []string) (Negotiated, error)；SetStrictSupport(peerSupports bool) (StrictStatus, error)；BeginRekey() (RekeyPermit, error)；FinishRekey(permit RekeyPermit) (RekeyResult, error)；SendPacket(size int) (PacketRecord, error)；ReceivePacket(size int) (PacketRecord, error)；Sequence(direction string) (uint64, error)；Status() SessionStatus；Stats() StrictKexStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 版本字符串必须非空并以 SSH-2.0- 开头，否则返回 ErrInvalidRequest；版本交换只允许在初始阶段发生一次，重复调用返回 ErrInvalidState。
2. 算法协商必须在版本交换之后，双方列表都不能为空；按本地列表顺序取第一个对端也支持的算法，返回算法名与两侧下标；没有共同算法返回 ErrNoCommonAlgorithm；对端列表里出现未知算法只忽略该项，不影响其余选择；协商只允许一次。
3. 严格模式确认必须在协商之后且只允许一次；对端支持时进入严格模式，对端不支持时进入弱化模式并留下可读原因，不得静默按普通模式继续。
4. 严格模式确认后进入数据传输阶段，代际为 1；发送与接收按方向分别记账，方向取 out 与 in，两个方向的序列号都从 0 开始。
5. 报文长度必须在 1 到 65536 之间，否则返回 ErrInvalidRequest，且不消耗序列号。
6. 换钥只能在数据传输阶段发起；每次换钥把目标代际加一，并返回带目标代际的许可；同一时刻只能存在一次未完成的换钥。
7. 完成换钥的许可必须与当前目标代际匹配，不匹配返回 ErrBadPermit 且状态不变；不在换钥阶段调用完成换钥返回 ErrInvalidState。
8. 严格模式下完成换钥必须把发送与接收序列号同时重置为 0，并在结果里报告已重置与两个方向的当前序号；非严格模式下序号继续累加，不得假装重置。
9. 换钥期间仍可接收报文，收到的报文按旧代际记入接收序列，直到本次换钥完成才切换到新代际。
10. 同一连接的换钥次数受 MaxRekeys 限制，达到上限后发起换钥返回 ErrRekeyBudget 并保持当前代际；非正上限表示不限制。
11. Sequence 只接受 out 与 in，返回该方向下一个序号，未知方向返回 ErrUnknownDirection；Status 报告阶段、算法、严格标记、弱化标记、代际与两个方向的序号，阶段取 init、version、negotiated、data、rekey；Stats 返回发送与接收的报文数、字节数及换钥次数。
12. 快照必须保留版本、算法、严格与弱化标记、阶段、代际、序号、换钥次数和未完成许可；恢复后代际与序号继续，空载荷或不可识别载荷返回 ErrBadSnapshot 且现有状态不变。

硬约束：同一连接的并发发送只能拿到互不重复的序号（并发/原子）；协商结果只由双方列表与本地优先顺序决定（确定性/顺序）；换钥次数与报文长度都是硬上限（上限/预算）；快照恢复不得回退代际或重置换钥次数（快照/恢复）。

请交回一次严格模式换钥前后的序号对照、一次非严格换钥的序号延续结果，以及达到换钥上限后的代际与错误值；不得改动随附检查、跳过或按固定输入写死，只做本地实现且仅依赖标准库。

## 运行方式

```bash
go test ./...
```
