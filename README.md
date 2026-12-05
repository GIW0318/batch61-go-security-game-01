# batch61-go-safety-net-03

模块路径：`gsb/batch61-go-safety-net-03`
包名：`task`
实现文件：`tls_renegotiation_policy.go`
用例目录：`tests/`

## 题面

一条已经建立的连接在证书主体变化后仍沿用旧权限；对端在策略禁止再协商时反复发起请求，连接没有被终止；绑定校验值已经变化，协商却继续成功。范围是 `gsb/batch61-go-safety-net-03` 的 `tls_renegotiation_policy.go`，包名 `task`，核心类型 `TlsRenegotiationPolicy`，负责会话登记、发起方许可、绑定校验、证书身份变化与再协商上限。所有状态变化只由显式请求驱动。

公开接口：
NewTlsRenegotiationPolicy(cfg RenegotiationConfig) *TlsRenegotiationPolicy
Config() RenegotiationConfig
Establish(sessionID, subject, issuer, binding string) error
RequestRenegotiation(sessionID, initiator, binding, subject, issuer string) (RenegotiationResult, error)
Reauthenticate(sessionID, credential string) error
Terminate(sessionID string) error
Lookup(sessionID string) (SessionState, bool)
Sessions() []SessionState
Stats() RenegotiationStats
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. Establish 要求会话标识、证书主体、签发者和绑定校验值都非空；重复会话返回 ErrSessionExists；成功登记后代际为一、状态为活动、待认证标记为 false。
2. 再协商的发起方只能是 peer 或 server，绑定校验值、证书主体和签发者都必须非空，否则返回 ErrInvalidRequest；未知会话返回 ErrSessionNotFound。
3. 服务端发起的再协商在参数一致时直接生效，代际加一，再协商次数加一，返回结果不带待认证标记。
4. 对端发起的再协商只有在 AllowPeerInitiated 为真时才生效；策略禁止时必须拒绝并返回 ErrPeerRenegotiationDenied，并把连接置为已终止，而不是忽略请求后继续使用旧会话。
5. 绑定校验值必须与首次握手登记的值一致；不一致立即终止连接并返回 ErrBindingMismatch，之后任何再协商都返回 ErrSessionTerminated。
6. 证书主体变化时必须进入待重新认证状态，不沿用旧会话权限；证书主体不变但签发者变化时同样需要重新认证；身份变化时返回 ReauthRequired 为 true 的结果且不报错。
7. Reauthenticate 要求会话存在且处于待重新认证状态，凭据非空；成功后清除待认证标记、恢复活动状态、代际加一、再协商次数加一；待认证期间会话不能收发业务数据。
8. 再协商次数达到 MaxRenegotiations 后，下一次请求必须终止连接并返回 ErrRenegotiationLimit；非正上限表示不限制。
9. 已终止会话上的再协商返回 ErrSessionTerminated；Terminate 对未知会话返回 ErrSessionNotFound，对已终止会话重复调用视为成功；终止后保留原绑定值与代际用于审计。
10. 同一会话的并发再协商只能有一个进入，其余必须按终止或拒绝处理；Sessions 按会话标识升序返回，Stats 返回会话数、活动数、终止数、待认证数、再协商数与对端被拒数。
11. 快照必须保留全部会话的绑定值、主体、签发者、代际、再协商次数、活动与待认证标记以及计数器，恢复后继续按原代际递增；Restore 拒绝空载荷或无法识别的载荷并保持现有状态。

硬约束：再协商次数有上限，超过上限必须终止连接（上限/预算）；绑定校验值不一致必须立即终止且不得降级为忽略（失败关闭）；证书身份变化必须重新认证，不得沿用旧权限（顺序/归属）；同一会话的并发再协商只能进入一个，会话状态与计数器必须随快照往返（并发/原子、快照/恢复）。

请交回对端被拒后的连接状态、绑定校验失败后的后续请求结果，以及身份变化前后的代际与权限标记。

## 运行方式

```bash
go test ./...
```
