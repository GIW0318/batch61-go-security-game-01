# batch61-go-safety-vuln-04

模块路径：`gsb/batch61-go-safety-vuln-04`
包名：`task`
实现文件：`csrf_token_ledger.go`
用例目录：`tests/`

## 题面

会话建立后签发的请求令牌在跨站提交场景里出现了三种互相矛盾的结论：同一枚令牌被两个并发请求同时放行；令牌在会话换代后仍能通过核对；按转账动作签发的令牌被拿去执行删除动作也能通过。令牌既没有和动作绑定，也没有和会话代际绑定，来源核对只看登记过与否，不看请求实际来自哪里。

模块 gsb/batch61-go-safety-vuln-04 的文件 csrf_token_ledger.go 需要实现包名 task、核心类型 CsrfTokenLedger，负责会话登记与换代、来源策略登记与撤销、令牌签发、令牌核销、过期清理以及状态快照。

公开接口：NewCsrfTokenLedger(cfg LedgerConfig) *CsrfTokenLedger；Config() LedgerConfig；SetNow(now time.Time)；CreateSession(sessionID string) error；RotateSession(sessionID string) (int, error)；SessionGeneration(sessionID string) (int, bool)；RegisterSource(sessionID, origin string) error；RevokeSource(sessionID, origin string) error；IssueToken(sessionID, action string) (Token, error)；VerifyToken(req VerifyRequest) (Token, error)；LookupToken(sessionID, tokenID string) (Token, bool)；PurgeExpired() int；Stats() LedgerStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. 会话标识为空返回 ErrInvalidRequest；重复登记返回 ErrSessionExists；未知会话返回 ErrSessionNotFound；新会话代际从一开始；查询未知会话的代际返回 false。
2. 来源标识为空返回 ErrInvalidRequest；同一来源重复登记视为成功；撤销未登记来源返回 ErrSourceNotFound；来源比较前按协议、主机名与默认端口归一。
3. 令牌必须同时绑定会话、当前代际与动作，签发时刻取当前逻辑时刻，到期时刻按配置时限推算；非正时限表示不过期。
4. 核销要求来源已登记、令牌存在、代际等于当前代际、动作一致、未过期且未核销；任一不满足按对应错误拒绝，拒绝不得改变令牌状态。
5. 同一令牌并发核销只允许一次成功，其余请求必须看到已核销结论；成功核销返回的令牌必须带已核销标记。
6. 动作不一致返回 ErrActionMismatch，且令牌仍可被原动作使用；代际不一致返回 ErrStaleGeneration；未知令牌返回 ErrTokenNotFound。
7. 会话换代把代际加一并使全部旧令牌立即失效；换代不得自动签发新令牌，新令牌必须按新代际单独签发。
8. 每会话活动令牌数受配置上限约束，达到上限返回 ErrTokenLimit 且不创建令牌；已核销与已过期令牌不占名额。
9. 过期判定以到期时刻为界，逻辑时刻落在到期时刻按已过期处理；清理操作移除过期令牌并返回移除数量，同时累计过期计数；统计返回会话数、来源数、活动令牌数、已核销数、累计过期数以及接受与拒绝次数。
10. 请求同时携带表单令牌与头部令牌时，两者必须一致，否则返回 ErrTokenMismatch；只携带其一时按该值核对。
11. 安全方法请求只校验令牌有效性与绑定关系，不触发核销；非安全方法每次成功核对都必须核销。
12. 快照保留会话代际、来源集合、全部令牌及其核销与到期状态、计数；恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变。

硬约束：同一令牌的并发核销必须原子完成，只能有一个请求成功（并发/原子）；会话代际、来源集合、核销状态与计数必须随快照往返（快照/恢复）；每会话活动令牌数封顶，超限失败关闭且不淘汰已有令牌（上限/预算）。

请交回同一令牌并发核销的成功次数、会话换代前后旧令牌的核对结论，以及活动令牌达到上限时的失败计数。

## 运行方式

```bash
go test ./...
```
