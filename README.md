# batch61-go-safety-auth-18

模块路径：`gsb/batch61-go-safety-auth-18`
包名：`task`
实现文件：`phone_factor_cooling.go`
用例目录：`tests/`

## 题面

手机号换绑后立刻被用于接收一次性口令，冷却窗口没有生效；解绑再绑定同一号码时，旧代际的冷却被沿用；可信标记还能把冷却缩短。这些现象让第二因子无法确认号码确实由本人控制。需要在模块 `gsb/batch61-go-safety-auth-18` 的文件 `phone_factor_cooling.go` 中实现包名 `task`、核心类型 `PhoneFactorCooling` 的手机号第二因子冷却：绑定代际、冷却窗口、一次性口令与找回入口。

公开接口：NewPhoneFactorCooling(cfg PhoneFactorConfig) *PhoneFactorCooling；Config() PhoneFactorConfig；SetNow(now time.Time)；RegisterSession(userID, sessionID string) error；Bind(userID, sessionID, phone string, confirmed, trusted bool) (PhoneBinding, error)；RemoveBinding(userID string) error；IssueCode(userID, phone string) (string, error)；VerifyCode(userID, phone, code string) (FactorVerdict, error)；AuthenticateWithPhone(userID, phone string) (FactorVerdict, error)；RequestRecovery(userID, phone string) (FactorVerdict, error)；RecoveryPriority(userID string) int；Lookup(userID string) (PhoneBinding, bool)；Stats() PhoneStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 会话标识与用户标识必须非空；重复会话返回 ErrSessionExists；绑定必须使用属于该用户且已登记的会话，未知会话返回 ErrSessionUnknown，用户不符返回 ErrSessionMismatch。
2. 绑定必须显式确认，confirmed 为假返回 ErrConfirmationRequired；号码为空返回 ErrInvalidRequest。
3. 首次绑定建立第 1 代，记录不可逆指纹、绑定时刻、冷却截止与可信标记；记录中不得保存明文号码。
4. 换绑使旧号码立即失效，新代际为旧代际加一，冷却从当前时刻重新计算；旧号码之后的签发、核销与认证都返回 ErrBindingUnknown。
5. RemoveBinding 把当前绑定置为失效；未知用户返回 ErrUserUnbound；解绑不改变代际编号，查询仍能看到失效记录与代际；解绑后该用户的签发、核销与认证返回 ErrUserUnbound；解绑后重新绑定同一号码也按新代际处理，冷却重新开始。
6. 冷却截止之前，IssueCode、VerifyCode 与 AuthenticateWithPhone 一律拒绝并返回 ErrCooling；当前时刻等于冷却截止时视为冷却结束。
7. IssueCode 每次生成一个一次性口令并返回；未核销口令数量受 MaxActiveCodes 限制，超限返回 ErrCodeBudget。
8. VerifyCode 在冷却结束后校验口令；空口令返回 ErrInvalidRequest，错误口令返回 ErrCodeMismatch，已核销口令返回 ErrCodeUsed；校验成功返回可用结论并核销口令。
9. AuthenticateWithPhone 只判断绑定状态与冷却，返回可用或冷却中结论，不消耗口令。
10. 可信标记不能缩短冷却，只能在冷却结束后影响找回优先级；冷却期间的找回请求不得走该号码。
11. Stats 返回用户数、绑定记录数、冷却中数量、活动数量、换绑次数、签发数、核销数与拒绝数；冷却中数量按当前时刻与冷却截止实时计算；同一用户只有一条活动绑定。
12. 快照保留代际、指纹、冷却截止的绝对时刻、可信标记、口令核销状态与统计；恢复后冷却按原绝对时刻判断，不得按恢复时刻重新计时；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变。

硬约束：绑定、换绑与解绑必须原子完成，并发绑定只能留下一条活动绑定且代际连续递增（并发/原子）；冷却截止按绝对时刻保存，快照恢复后不得重置或缩短（快照/恢复）；同一口令只能核销一次，再次核销与重复绑定都必须幂等拒绝（幂等/顺序）；冷却窗口只由绑定时刻决定，可信标记不能改变（确定性）。

请交回首次绑定与换绑后的代际变化、冷却边界前后签发与认证的结论，以及快照恢复后冷却截止与剩余可用状态。

## 运行方式

```bash
go test ./...
```
