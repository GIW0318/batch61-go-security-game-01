# batch61-go-safety-auth-16

模块路径：`gsb/batch61-go-safety-auth-16`
包名：`task`
实现文件：`auth_failure_budget.go`
用例目录：`tests/`

## 题面

同一账号在多个登录入口连续失败后，账号、凭据与租户三层的失败计数互相对不上：有的入口只把失败记在凭据上，账号层仍是零；账号已经被锁定，用正确口令仍能通过；某个凭据认证成功，却把同账号其他凭据和整个租户的计数一起清掉。需要在模块 `gsb/batch61-go-safety-auth-16` 的文件 `auth_failure_budget.go` 中实现包名 `task`、核心类型 `AuthFailureBudget` 的三层失败预算：按账号、按凭据、按租户分别计账，锁定阶段只增不减，直到恢复流程显式解除。

公开接口：NewAuthFailureBudget(cfg BudgetConfig) *AuthFailureBudget；Config() BudgetConfig；SetNow(now time.Time)；RecordFailure(tenantID, accountID, credentialID string) (Decision, error)；RecordSuccess(tenantID, accountID, credentialID string) (Decision, error)；Evaluate(tenantID, accountID, credentialID string) (Decision, error)；RecoverAccount(tenantID, accountID string) error；State(tenantID, accountID, credentialID string) (FailureState, bool)；Stats() BudgetStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 三个标识都必须非空，空值返回 ErrInvalidRequest，且不得改动任何计数或锁定状态。
2. 每次失败必须把凭据、账号、租户三层计数一起加一，只落其中一层视为无效；结果里返回三层计数与当前阶段。
3. 账号计数达到 AccountWarn 进入警告阶段，达到 AccountLock 进入账号锁定；锁定后重复失败只增加计数，不改变阶段。
4. 凭据计数达到 CredentialLock 只锁定该凭据，同账号其他凭据仍可继续评估与认证。
5. 租户计数达到 TenantLock 后整个租户进入限速，租户下任意账号的评估都返回租户限速原因。
6. Evaluate 对未锁定且未限速的主体返回允许；凭据锁定返回凭据锁定原因，账号锁定返回账号锁定原因，租户限速优先于两者。
7. RecordSuccess 只把当前凭据的计数清零，账号计数、租户计数、账号阶段以及同账号其他凭据的计数必须保持不变。
8. 任一层处于锁定或限速时 RecordSuccess 必须失败并保持原状态，不得借成功认证绕过锁定。
9. RecoverAccount 只对已锁定的账号生效，解除账号锁定并把该账号及其名下凭据计数清零；租户计数不得因此改变；未锁定或未知账号返回 ErrRecoveryNotNeeded。
10. Stats 返回租户、账号、凭据、被锁账号、被锁凭据、被限速租户、恢复次数与失败总数；未知主体不出现在统计里。
11. 快照必须保留三层计数、锁定阶段、锁定标记、恢复次数与最近失败时刻；恢复后继续失败要接着原有计数累加，不能从零开始。
12. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot，已有状态保持不变；Config 始终返回构造时的配置。

硬约束：三层计数必须在同一次调用里原子提交，并发失败不得只落其中一层，也不得丢计数（并发/原子）；锁定阶段只增不减，只有 RecoverAccount 能解除，重复失败不得把阶段回退（幂等/顺序）；成功认证只清当前凭据，账号与租户计数供整体限速使用，不能因单个账号解除而归零（归属隔离）；快照往返后计数、阶段与时刻必须与保存前一致（快照/恢复）。

请交回三层计数在连续失败后的对照、账号恢复前后租户计数的差异，以及成功认证后同账号其他凭据的计数快照。所有行为只依赖标准库与内存状态，按固定输入顺序重复执行必须得到同一结果。

## 运行方式

```bash
go test ./...
```
