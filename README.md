# batch61-go-safety-net-09

模块路径：`gsb/batch61-go-safety-net-09`
包名：`task`
实现文件：`ldap_referral_guard.go`
用例目录：`tests/`

## 题面

目录查询在跟随引用时出了两类事故：一次引用指向未登记的主机，查询端仍然跟了过去，并把当前绑定凭据带到了新主机；另一次引用指向当前主机的别名，查询端却把它当成跨主机，丢弃了本可继续使用的凭据；还有一条引用链在跳数上限内绕回了已访问主机，查询一直没有终止。需要在模块 `gsb/batch61-go-safety-net-09` 的文件 `ldap_referral_guard.go` 中实现包名 `task`、核心类型 `LdapReferralGuard` 的引用跳转约束：登记主机与别名、会话绑定、引用目标核对、凭据转发许可与跳数记账。

公开接口：NewLdapReferralGuard(cfg ReferralConfig) *LdapReferralGuard；Config() ReferralConfig；RegisterHost(host string) error；RegisterAlias(alias, canonical string) error；IsRegistered(host string) bool；Open(sessionID, host, credential string, secure bool) (SessionInfo, error)；Query(sessionID, baseDN string) (QueryInfo, error)；Refer(sessionID string, ref Referral) (ReferralDecision, error)；Rebind(sessionID, credential string, secure bool) (SessionInfo, error)；Session(sessionID string) (SessionInfo, bool)；Close(sessionID string) error；Stats() ReferralStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 主机名与引用目标都归一化为小写并去掉末尾点；RegisterHost 空值返回 ErrInvalidRequest，重复登记视为成功；IsRegistered 对别名按其登记主机判定。
2. RegisterAlias 要求别名与登记主机都非空，空值返回 ErrInvalidRequest，登记主机未登记返回 ErrUnknownHost；同一别名重复指向同一主机视为成功，指向另一主机返回 ErrAliasConflict；别名不得与登记主机同名，违反返回 ErrInvalidRequest。
3. Open 要求会话标识、主机与凭据非空，主机未登记返回 ErrHostNotRegistered，会话标识重复返回 ErrSessionExists；新会话从零跳、bound 状态开始，并记录传输是否安全。
4. Query 要求会话存在且处于已绑定状态，会话不存在返回 ErrSessionNotFound，查询基准名非空；返回当前主机与已完成跳数；处于待重新绑定状态返回 ErrRebindRequired。
5. Refer 每次只处理一条引用；目标主机为空返回 ErrInvalidRequest；目标未登记时拒绝跟随并返回 ErrUnregisteredTarget，拒绝计数加一；会话不存在返回 ErrSessionNotFound。
6. 引用目标与当前主机是同一登记主机（含别名）时视为同主机，跟随并保留当前凭据，不需要重新绑定。
7. 引用目标为另一主机时，只有当前会话使用安全传输且目标支持安全传输才允许跟随；目标只能明文传输时即使已登记也拒绝并返回 ErrInsecureTarget。
8. 跟随另一主机后凭据不得转发：会话进入待重新绑定状态，跳数加一，记录已访问主机，必须由调用方用新凭据重新绑定后才能继续查询。
9. 跳数达到 MaxHops 后再跟随返回 ErrHopLimit，会话终止并返回拒绝结果；非正上限表示不允许任何跳转。
10. 目标主机已在已访问集合内时，即使跳数未到上限也返回 ErrReferralLoop 并拒绝跟随。
11. Rebind 只在 rebinding 状态生效，其他状态返回 ErrInvalidState，凭据为空返回 ErrInvalidRequest，成功后回到 bound 状态并可更新传输安全标记；Close 终止会话，重复关闭返回 ErrSessionNotFound；状态取 bound 与 rebinding，Stats 返回会话数、引用数、跟随数与拒绝数。
12. 快照保留配置、登记主机、别名、会话、跳数、已访问主机与凭据状态；恢复后跳数继续，空载荷或不可识别载荷返回 ErrBadSnapshot 且现有状态不变。

硬约束：同一会话的并发跨主机跟随只能有一个成功，其余在待重新绑定状态下被拒绝（并发/原子）；是否可跳只由登记集合、传输要求、已访问集合与跳数上限决定（确定性/顺序）；跳数上限是硬上限（上限/预算）；快照恢复不得把跳数与已访问集合清零（快照/恢复）。

请交回一次跨主机跟随后的凭据状态、跳数达到上限时的终止结果，以及快照恢复后的已访问主机列表；不得改动随附检查、跳过或按固定输入写死，只做本地实现且仅依赖标准库。

## 运行方式

```bash
go test ./...
```
