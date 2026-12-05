# batch61-go-safety-auth-13

模块路径：`gsb/batch61-go-safety-auth-13`
包名：`task`
实现文件：`authzid_proxy_arbiter.go`
用例目录：`tests/`

## 题面

外部认证接入后出现了授权身份越界：认证身份相同却直接以另一个授权身份写入；代理许可到期后原先建立的会话仍能继续写入；许可被撤销后新建会话被拦住，旧会话却照常写入。审计事件显示部分请求的认证身份与授权身份来自不同代际，代入关系还被继续传递到第三层。更麻烦的是，许可刷新与撤销在并发请求下没有明确先后，部分写入既不属于撤销前也不属于撤销后。需要在模块 `gsb/batch61-go-safety-auth-13` 的文件 `authzid_proxy_arbiter.go` 中实现包名 `task`、核心类型 `AuthzidProxyArbiter` 的身份切换仲裁：代理许可、会话绑定、代入与写操作校验。

公开接口：NewAuthzidProxyArbiter(cfg ProxyConfig) *AuthzidProxyArbiter；Config() ProxyConfig；SetNow(now time.Time)；GrantProxy(grantor, grantee string, expiresAt time.Time) error；RevokeProxy(grantor, grantee string) error；Bind(authnID, authzID, mechanism string, ttl time.Duration) (Session, error)；Impersonate(sessionID, targetAuthzID string) (Session, error)；Write(sessionID, record string) error；RevokeSession(sessionID string) error；Session(sessionID string) (Session, bool)；Stats() ProxyStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 认证身份、认证方式与会话截止期必须有效，空值或非正截止期返回 ErrInvalidRequest。
2. 请求的授权身份与认证身份相同时建立直接会话，不要求代理许可；不同时必须命中未过期的代理许可，否则返回 ErrProxyNotGranted。
3. GrantProxy 要求授权方与受权方都非空且不相同，截止时刻必须晚于当前时刻；授权方或受权方为空、两者相同返回 ErrInvalidRequest，截止不晚于当前时刻返回 ErrInvalidGrant；重复授予同一对主体按刷新截止处理，许可数量受每个授权方上限约束，许可刷新与撤销必须原子生效，并发刷新与撤销不得留下半更新状态。
4. RevokeProxy 删除一对许可；不存在的许可返回 ErrGrantUnknown，撤销后新发起的代理绑定必须失败。
5. 会话建立后必须能按标识查回认证身份、授权身份、认证方式、签发与截止时刻，并区分直接会话与代理会话。
6. 代理许可到期后，已建立的代理会话发起写操作返回 ErrReadOnly；直接会话不受影响；会话本身过期后写操作返回 ErrSessionExpired。
7. 代理许可被撤销或名单缩窄后，已建立的代理会话不得继续写入，写操作必须返回 ErrReadOnly。
8. 代入关系不可传递：直接会话可按代理许可代入另一个授权身份，未命中许可返回 ErrProxyNotGranted；从代理会话再发起二级代入必须整单拒绝并返回 ErrNestedProxy，不得建立新会话；代入目标为空返回 ErrInvalidRequest。
9. 授权身份为空时按认证身份处理，按直接会话建立，不视为代理，也不要求代理许可。
10. RevokeSession 立即失效；之后写操作返回 ErrSessionRevoked，重复撤销返回 ErrSessionRevoked，未知会话返回 ErrSessionUnknown；撤销后的会话仍可按标识查回并带撤销标记。
11. 快照必须保留许可、会话、撤销标记与截止时刻；恢复后已过期许可不得复活，已撤销会话仍不可写，直接会话与代理会话的区分保持不变；Stats 返回会话数、代理会话数、许可数、已撤销会话数与写入次数。
12. Restore 不接受空载荷或畸形载荷，返回 ErrBadSnapshot 且现有状态不变。

硬约束：撤销会话与写操作必须线性化，撤销返回后的写一律拒绝（并发/原子）；许可到期后已有代理会话降为只读，写操作失败关闭（时间边界/失败关闭）；快照往返后许可与会话状态必须一致（快照/恢复）。

请交回代理许可到期前后的写操作结论、会话撤销与写入的并发结果，以及恢复后代理会话的写权限状态。

## 运行方式

```bash
go test ./...
```
