# batch61-go-safety-net-04

模块路径：`gsb/batch61-go-safety-net-04`
包名：`task`
实现文件：`smb_signing_negotiation.go`
用例目录：`tests/`

## 题面

文件服务会话协商完成后出现策略漂移：服务端声明必须签名，未签名报文仍被接受；只启用签名就绕过了加密要求；方言回退之后签名强制失效。范围是 `gsb/batch61-go-safety-net-04` 的 `smb_signing_negotiation.go`，包名 `task`，核心类型 `SmbSigningNegotiation`，负责方言选择、签名与加密要求合并、会话密钥代际和报文判定。服务端与对端的能力都在协商时一次确定。

公开接口：
NewSmbSigningNegotiation(cfg SmbConfig) *SmbSigningNegotiation
Config() SmbConfig
Negotiate(caps PeerCapabilities) (SessionNegotiation, error)
AcceptPacket(sessionID string, keyGeneration int, signed, encrypted bool) (PacketVerdict, error)
RotateSessionKey(sessionID string) (int, error)
CloseSession(sessionID string) error
LookupSession(sessionID string) (SessionNegotiation, bool)
Sessions() []SessionNegotiation
Stats() SmbStats
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. Negotiate 要求会话标识非空且对端至少提供一个方言，否则返回 ErrInvalidRequest；重复会话标识返回 ErrSessionExists。
2. 会话数达到 MaxSessions 时返回 ErrSessionBudget；非正上限表示不限制。
3. 方言只能从服务端方言与对端方言的交集中选择，顺序按服务端偏好；交集为空返回 ErrNoCommonDialect；选择的方言必须同时出现在双方列表中。
4. 服务端要求签名而对端不支持时拒绝建立会话并返回 ErrSigningRequired；要求加密而对端不支持时返回 ErrEncryptionRequired；方言选择不得绕过签名强制，失败不得留下半条会话。
5. 签名策略分为 required、allowed、disabled：服务端强制为 required，对端支持但服务端未强制为 allowed，其余为 disabled；会话同时记录加密要求、签名支持与初始密钥代际一；同一会话的签名策略在建立后不再改变。
6. AcceptPacket 先核对会话存在且未关闭，再核对接包携带的密钥代际；代际低于或高于当前值都返回 ErrStaleKey，不得用旧代际继续判定。
7. 加密要求存在时，未加密报文返回 ErrEncryptionRequired 并拒绝；签名不能替代加密，只有同时满足加密要求才继续判定；此类拒绝只作用于当前报文，不终止会话。
8. 签名强制时，未签名报文必须终止会话并返回 ErrSigningRequired；已签名报文正常接受。
9. 签名只是允许而未强制时，未签名报文仍要按策略标记为未签名而不是直接丢弃，报文按接受处理并留下可查标记。
10. CloseSession 对未知会话返回 ErrSessionNotFound，对已关闭会话重复调用视为成功；已关闭会话上的报文返回 ErrSessionClosed；RotateSessionKey 只对活动会话生效并把代际加一。
11. Stats 返回会话数、活动数、要求签名的会话数、要求加密的会话数、接受报文数、拒绝报文数与密钥轮换数；快照必须保留会话的方言、签名策略、加密要求、密钥代际与关闭状态，恢复后旧代际报文仍按当前代际拒绝，恢复后的会话继续按原密钥代际判包；Restore 拒绝空载荷或无法识别的载荷并保持现有状态。

硬约束：签名强制与加密要求分别独立判定，任一不满足即失败关闭（失败关闭）；密钥代际只增不减，旧代际报文必须拒绝（顺序）；会话数按 MaxSessions 封顶（上限/预算）；会话状态与报文计数器必须随快照往返，方言选择不得绕过安全要求（快照/恢复、确定性）。

请交回未签名报文在强制与允许两种策略下的结论、只签名不加密报文的判定，以及方言回退后的签名要求。

## 运行方式

```bash
go test ./...
```
