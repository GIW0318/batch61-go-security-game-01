# batch61-go-safety-auth-04

模块路径：`gsb/batch61-go-safety-auth-04`
包名：`task`
实现文件：`session_state_propagator.go`
用例目录：`tests/`

## 题面

浏览器会话在一个依赖方完成登录后，另一个依赖方仍持有上一代际的会话状态句柄并继续当作有效；登出再登录后旧句柄又恢复可用；句柄记录没有上限，长期运行时旧记录不断累积。这些问题使依赖方无法判断一个句柄属于哪个浏览器会话代际，也无法确认代际推进后旧句柄是否已经失效。需要在模块 gsb/batch61-go-safety-auth-04 的文件 session_state_propagator.go 中实现包名 task、核心类型 SessionStatePropagator 的会话状态传播：依赖方登记、浏览器会话代际、按依赖方派生句柄、代际推进、登出失效与最旧淘汰。

公开接口：NewSessionStatePropagator(cfg PropagatorConfig) *SessionStatePropagator；Config() PropagatorConfig；RegisterRelyingParty(rpID string) error；RemoveRelyingParty(rpID string) error；Login(browserID string) (int, error)；Logout(browserID string) error；Advance(browserID string, expectedGeneration int) (int, error)；IssueHandle(browserID, rpID string) (SessionHandle, error)；LookupHandle(rpID, handleID string) (SessionHandle, error)；Stats() PropagatorStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：1) 依赖方标识为空时登记返回 ErrInvalidRequest；重复登记返回 ErrRelyingPartyExists；移除未登记依赖方返回 ErrRelyingPartyNotFound，移除时标识为空返回 ErrInvalidRequest。2) 移除依赖方后，其名下句柄转为无效，之后为该依赖方签发句柄返回 ErrRelyingPartyUnknown。3) 登录时浏览器标识为空返回 ErrInvalidRequest；同一浏览器已有活动会话返回 ErrSessionExists；新浏览器的首个代际为 1，每个浏览器的代际计数只增不减。4) 登出时浏览器标识为空返回 ErrInvalidRequest，没有活动会话返回 ErrNoSession；登出把该浏览器的全部句柄置为无效并结束会话，但代际计数保留。5) 代际推进必须携带期望代际，当前代际与期望不符返回 ErrGenerationConflict 且不改变状态；并发推进只有一个调用成功，新代际为旧代际加一，任何情况下都不得回退。6) 签发句柄时浏览器或依赖方标识为空返回 ErrInvalidRequest；依赖方未登记返回 ErrRelyingPartyUnknown；浏览器没有活动会话返回 ErrNoSession。7) 句柄绑定浏览器、依赖方与代际；同一浏览器同一依赖方同一代际重复签发返回同一句柄标识，不同依赖方或不同代际得到不同标识。8) 查询句柄时句柄不存在返回 ErrHandleUnknown；句柄不属于发起查询的依赖方返回 ErrHandleNotForRelyingParty；发起查询的依赖方未登记时统一返回 ErrRelyingPartyUnknown，不得根据句柄是否存在泄露浏览器会话信息。9) 代际推进后，旧代际的有效句柄必须转为已变更状态，不能被删除或当作未登记。10) 登出后重新登录必须得到新的代际，旧句柄在任何依赖方都不得恢复为有效。11) 句柄记录数受 MaxHandles 限制，达到上限时按签发先后淘汰最旧记录，非正上限表示不限制；Stats 统计会话数、依赖方数、有效句柄、已变更句柄、无效句柄与淘汰数。12) 快照保留配置、每个浏览器的代际计数、活动会话、依赖方集合与全部句柄，恢复后代际继续从原值推进；Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有内容不变。

硬约束：代际只能单调推进，并发推进只有一个胜者（并发/原子）；句柄必须绑定签发时的依赖方，不可跨依赖方复用（归属）；句柄记录满额时按最旧淘汰（上限/预算）；同一浏览器同一依赖方同一代际的句柄标识必须稳定（确定性）。请交回跨依赖方句柄的查询结论、代际推进后旧句柄的状态，以及登出再登录前后的句柄差异。

## 运行方式

```bash
go test ./...
```
