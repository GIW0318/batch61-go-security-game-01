# batch61-go-safety-auth-10

模块路径：`gsb/batch61-go-safety-auth-10`
包名：`task`
实现文件：`otp_secret_rotation.go`
用例目录：`tests/`

## 题面

一次性口令凭据换代时，新密钥刚登记就被当成唯一有效密钥，旧密钥立刻失效；重叠窗口里两个密钥对同一个口令值分别计数，导致同一口令被接受两次；确认动作之后旧密钥又被重新启用，重叠截止过去后未确认的新密钥却仍在放行。范围是模块 gsb/batch61-go-safety-auth-10 的 otp_secret_rotation.go，包名 task，核心类型 OtpSecretRotation，负责维护每个用户的一次性口令密钥代际、重叠窗口、已用口令值与确认或回滚后的唯一代际。

公开接口：NewOtpSecretRotation(cfg OtpConfig) (*OtpSecretRotation, error)；Config() OtpConfig；SetNow(now time.Time)；Register(userID string, secret OtpSecret) (RotationState, error)；BeginRotation(userID string, pending OtpSecret) (RotationState, error)；Confirm(userID string) (RotationState, error)；Rollback(userID string) (RotationState, error)；Authenticate(userID, code string, step int) (AuthResult, error)；State(userID string) (RotationState, bool)；Stats() RotationStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 构造要求重叠时长大于零；不满足返回 ErrInvalidRequest。
2. 登记用户与初始密钥：用户标识、密钥标识非空，代际至少为 1，口令表至少有一条且步号非负、口令值非空；重复登记同一用户返回 ErrUserExists。
3. 登记后状态为 single，当前代际取自初始密钥；State 对未登记用户返回 false。
4. BeginRotation 要求用户已登记、新密钥代际恰好为当前代际加一、口令表合法；已处于重叠期返回 ErrRotationInProgress；成功后进入 overlap，重叠截止等于当前时刻加重叠时长，旧密钥继续有效。
5. 重叠期内当前密钥与待确认密钥都可认证；认证按步号取口令值，两个密钥各自查表。
6. 重叠期内同一口令值只能被接受一次，跨两个密钥共用同一份已用记录；重复出现返回拒绝理由 code_reused。
7. 重叠截止到达时尚未确认，整体回滚：待确认密钥立即失效，旧密钥保持唯一有效，状态变为 rolled_back，并且回滚本身不登记新的待确认密钥、不重新开启重叠窗口；截止之后再用新密钥的口令认证一律拒绝。
8. Confirm 只处理处于 overlap 的上下文；确认前到达截止时刻返回 ErrOverlapExpired 并先执行回滚；确认成功后新密钥成为唯一当前密钥，状态为 confirmed。
9. Rollback 把重叠期内的待确认密钥丢弃，旧密钥保持有效，状态为 rolled_back；未处于重叠期且从未登记待确认密钥时返回 ErrNoPendingRotation。
10. 认证输入要求口令值非空、步号非负；未登记用户返回 ErrUserNotFound；当前密钥与待确认密钥都不匹配时拒绝，理由 code_mismatch。
11. 统计给出用户数、当前重叠数、确认次数、回滚次数、已用口令值数量、接受数与拒绝数；确认与回滚的重复提交不得改变当前代际。
12. 快照必须保留每个用户的当前密钥、待确认密钥、重叠截止、已用口令值、状态、重叠时长配置与统计；Restore 拒绝空载荷或损坏载荷，返回 ErrBadSnapshot，且现有用户状态不变。

硬约束：同一口令值的并发认证只能成功一次（并发/原子）；确认之前旧密钥始终可用、确认之后新密钥唯一（顺序/幂等）；重叠截止触发回滚必须一次性完成，新密钥不得残留（失败关闭）；快照往返后截止时刻、已用记录与代际必须保持（快照/恢复）。

请交回同一口令值在重叠期内的接受次数、截止未确认后的新旧密钥认证结论，以及快照恢复后继续确认的代际变化。

## 运行方式

```bash
go test ./...
```
