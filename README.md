# batch61-go-safety-auth-01

模块路径：`gsb/batch61-go-safety-auth-01`
包名：`task`
实现文件：`ctap_pin_uv_token.go`
用例目录：`tests/`

## 题面

认证器在同一依赖方下连续执行注册与断言时，用户验证授权凭据出现三类异常：只授予断言权限的凭据被注册命令直接接受，权限被悄悄补齐；剩余次数已经用尽的凭据仍能继续放行；认证器复位后旧凭据记录仍在内存中被当成有效记录。这些现象让依赖方无法判断一次用户验证到底授权了哪些命令、还能使用几次。需要在模块 gsb/batch61-go-safety-auth-01 的文件 ctap_pin_uv_token.go 中实现包名 task、核心类型 CtapPinUvToken 的用户验证授权凭据管理：凭据签发、命令核销、权限收窄、按步到期、依赖方切换与复位失效。

公开接口：NewCtapPinUvToken(cfg UvTokenConfig) *CtapPinUvToken；Config() UvTokenConfig；SetStep(step uint64)；Step() uint64；BeginUserVerification(rpID string, granted, requested TokenPermission, uses, ttlSteps int) (UvTokenGrant, error)；SubmitCommand(tokenID, rpID string, cmd CommandKind) (UvTokenGrant, error)；InspectToken(tokenID string) (UvTokenGrant, bool)；RevokeToken(tokenID string) error；RevokeRelyingParty(rpID string) int；NoteUserVerificationFailure() int；Reset() int；Stats() UvTokenStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 依赖方标识为空、签发次数不为正或到期步数不为正时，签发返回 ErrInvalidRequest；用户验证授予的权限为空、请求权限为空，或请求权限超出授予集合，返回 ErrPermissionDenied。
2. 签发成功的凭据记录权限位、绑定依赖方、剩余次数、签发步、到期步与代际，状态为有效，初始代际为 1；活跃凭据数不超过 MaxActiveTokens，达到上限返回 ErrTokenBudget 且不落记录，非正上限表示不限制。
3. 提交命令时凭据不存在返回 ErrTokenNotFound；命令种类未知返回 ErrInvalidRequest；依赖方与凭据绑定不一致返回 ErrRelyingPartyMismatch，且不扣次数。
4. 凭据只允许执行其权限位覆盖的命令；缺少对应权限必须返回 ErrPermissionDenied 并保持次数与状态不变，不得因为命令类型而临时补权限。
5. 每条成功命令原子地扣减一次剩余次数；剩余次数减到零时凭据转为已耗尽并作废，之后不得再执行命令。
6. 凭据在逻辑步达到到期步时失效，返回 ErrTokenExpired；到期判定只读 SetStep 注入的步，不读系统时钟。
7. 已作废凭据执行命令返回 ErrTokenRevoked；重复作废或作废不存在的凭据返回 ErrTokenNotFound。
8. RevokeRelyingParty 只作废绑定到指定依赖方的有效凭据并返回数量；其他依赖方的凭据不受影响，未知依赖方返回 0。
9. NoteUserVerificationFailure 将全部有效凭据立即作废并返回数量，再次调用返回 0；之后仍可签发新凭据。
10. Reset 清空全部凭据记录并推进代际，复位后任何旧凭据标识都不得再被接受，代际不得回退。
11. Stats 按状态统计有效、已耗尽、已到期、已作废与总数，并报告当前逻辑步与代际；已到期判定在统计时也要生效。
12. 快照必须保留配置、逻辑步、代际、凭据记录与签发计数；恢复后逻辑步与代际从原值继续，旧凭据不得恢复为有效；Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有内容不变。

硬约束：同一凭据的并发命令必须原子核销，成功次数恰好等于签发次数（并发/原子）；权限只能从用户验证授予的集合内收窄，命令不得借一次调用扩大权限（权限收窄）；到期判定只依赖注入的逻辑步（确定性）；复位后的残留记录不得再被认可（失败关闭）。请交回权限不足与次数耗尽两类拒绝各自的凭据状态、逻辑步到期前后的核销差异，以及复位前后旧凭据标识的查询结论。

## 运行方式

```bash
go test ./...
```
