# batch61-go-safety-sys-11

模块路径：`gsb/batch61-go-safety-sys-11`
包名：`task`
实现文件：`cron_admission_guard.go`
用例目录：`tests/`

## 题面

定时条目的装载和运行出现越权与重叠：同一用户既在允许名单又在拒绝名单时仍被装载；上一实例尚未结束时，新的触发又启动了一个实例；运行环境里混入了不在白名单内的变量，变量名大小写不同还被当成两个变量。范围是 gsb/batch61-go-safety-sys-11 的 cron_admission_guard.go，核心类型 CronAdmissionGuard，负责用户准入策略、条目装载、实例触发、重叠跳过、环境清理与审计。

公开接口：NewCronAdmissionGuard(cfg CronConfig) *CronAdmissionGuard；Config() CronConfig；SetNow(now time.Time)；AllowUser(user string) error；DenyUser(user string) error；LoadEntry(entry JobEntry) (EntryInfo, error)；DisableEntry(entryID string) error；EnableEntry(entryID string) error；Trigger(entryID, instanceID string, env map[string]string) (RunInstance, error)；Finish(entryID, instanceID string) error；Instance(entryID, instanceID string) (RunInstance, bool)；Stats() CronStats；AuditLog() []CronEvent；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 用户标识与条目标识都必须非空；AllowUser 与 DenyUser 对重复用户视为成功，空值返回 ErrInvalidRequest。
2. 装载时先看拒绝名单：用户在拒绝名单中直接返回 ErrUserDenied；允许名单非空时，不在允许名单中的用户返回 ErrUserNotAllowed；允许名单为空时只按拒绝名单裁决。
3. 用户同时出现在允许与拒绝名单时以拒绝为准；条目属主按装载时的用户标识固定，后续名单变化不追溯已装载条目。
4. 条目名称与命令不得为空，环境变量名不得为空；同名条目重复装载返回 ErrEntryExists；每用户条目数受配置上限约束，超出返回 ErrEntryBudget；装载成功写一条审计记录，装载时刻使用模块时钟。
5. 禁用条目不再接受新触发，触发返回 ErrEntryDisabled；启用只恢复可触发标记，不改变已装载实例；重复禁用或启用视为成功，未知条目返回 ErrEntryNotFound。
6. Trigger 要求条目已装载且未禁用，实例号非空；同一实例号重复触发返回既有实例，不新建实例、不重复写审计，也不改变运行计数。
7. 同一任务标识已有运行中实例时，新触发进入跳过态并记录跳过原因；跳过实例不占用运行名额，也不启动第二个实例；上一实例结束后新的触发才进入运行态。
8. 运行实例的环境只保留白名单中的变量，白名单与传入变量名都按小写归一后比较；不在白名单中的变量全部丢弃，空值变量也保留但值为空。
9. 每用户同时运行的实例数受配置上限约束；达到上限的新触发返回 ErrRunBudget，不创建实例、不改变跳过计数。
10. Finish 只结束运行中的实例并记录结束时刻，结束成功写一条审计记录；重复结束同一实例视为成功且不改变结束时刻，未知实例返回 ErrInstanceNotFound。
11. 条目装载、禁用、实例创建与结束必须在同一临界区内完成；并发触发同一任务时最多只有一个进入运行态，其余进入跳过态或返回预算错误。
12. 快照保留用户名单、条目、禁用标记、实例状态、白名单配置、审计记录与计数；恢复后运行中实例继续保持运行态，空载荷或不可识别载荷返回 ErrBadSnapshot 且现有状态不变；Stats 报告条目数、禁用数、运行中、跳过、已结束与审计条数，审计记录使用模块时钟。

硬约束：条目装载、禁用与实例状态切换互斥（并发/原子）；同一实例号重复触发只运行一次（幂等/顺序）；每用户条目数与同时运行实例数都是硬上限（上限/预算）；环境清理只保留白名单变量，名单与变量名按小写归一（确定性）。

请交回一次重叠触发的跳过结论、一次环境清理后的变量集合，以及达到每用户运行上限时的拒绝计数；不得改动随附检查、跳过或按固定输入写死，只做本地实现且仅依赖标准库。

## 运行方式

```bash
go test ./...
```
