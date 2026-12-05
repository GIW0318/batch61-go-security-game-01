# batch61-go-safety-vuln-08

模块路径：`gsb/batch61-go-safety-vuln-08`
包名：`task`
实现文件：`package_hook_gate.go`
用例目录：`tests/`

## 题面

依赖包安装钩子在准入收紧后仍然出现越界：摘要变化的包沿用了旧的批准结论；钩子声明了网络访问却仍在受限目录里执行；脚本把工作目录之外的路径写进系统目录；声明的环境变量与实际环境不一致时也照常运行。批准本身没有绝对到期时刻，执行时长与输出也没有边界，导致安装过程无法复现。

模块 gsb/batch61-go-safety-vuln-08 的文件 package_hook_gate.go 需要实现包名 task、核心类型 PackageHookGate，负责包登记、钩子批准与撤销、批准核对、沙箱隔离执行、安装完成以及状态快照。

公开接口：NewPackageHookGate(cfg HookGateConfig) *PackageHookGate；Config() HookGateConfig；SetNow(now time.Time)；BeginInstall(pkg PackageID, scriptFingerprint string) (PackageState, error)；ApproveHook(pkg PackageID, approver string, ttl time.Duration) (Approval, error)；RevokeApproval(pkg PackageID) error；VerifyApproval(pkg PackageID) error；RunHook(pkg PackageID, script HookScript) (HookRun, error)；CompleteInstall(pkg PackageID) error；LookupApproval(pkg PackageID) (Approval, bool)；LookupPackage(pkg PackageID) (PackageState, bool)；Stats() HookStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. 包名、版本、摘要、根目录与脚本指纹任一为空返回 ErrInvalidRequest；同一包版本重复登记且摘要与指纹相同视为成功；摘要或指纹变化返回 ErrPackageExists；已安装包再次登记返回 ErrPackageInstalled。
2. 批准要求包已登记、批准人非空且有效时限为正；包不存在返回 ErrPackageNotFound，已有未到期且未撤销的批准返回 ErrAlreadyApproved。
3. 批准记录同时绑定包摘要与脚本指纹，签发时刻取当前逻辑时刻，并记录绝对到期时刻；批准到期或撤销后不得继续使用。
4. 批准核对依次检查批准存在、未撤销、未到期、摘要一致与指纹一致；缺失返回 ErrApprovalRequired，撤销返回 ErrApprovalRevoked，到期返回 ErrApprovalExpired，摘要不符返回 ErrDigestMismatch，指纹不符返回 ErrScriptMismatch。
5. 执行要求包处于已批准状态且尚未执行；未批准返回 ErrApprovalRequired，已执行返回 ErrHookAlreadyRan，已安装返回 ErrPackageInstalled。
6. 沙箱只允许在配置的临时根目录内设置工作目录与写入路径；工作目录越界、写入路径越界或声明网络访问都返回 ErrSandboxViolation。
7. 脚本声明的环境变量必须与实际环境逐键逐值相等，多一个键或少一个键都不允许；不一致返回 ErrEnvMismatch。
8. 执行时长超过配置上限或输出字节数超过配置上限返回 ErrBudgetExceeded，且不记录成功、不改变已执行标记。
9. 执行成功后包保持已批准状态并标记钩子已执行，返回带包名、版本、输出与时长的成功结果；同一包只允许成功执行一次。
10. 完成安装要求钩子已经成功执行，否则返回 ErrHookNotRun；完成后包转为已安装，重复完成返回 ErrPackageInstalled。
11. 同一包的多版本各自持有独立的摘要、指纹与批准记录；已安装包不因批准到期而回滚；钩子写入自身包目录按越界处理。
12. 快照保留包状态、摘要、指纹、批准及其绝对到期时刻与撤销标记、已执行标记与计数；恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变。统计返回包数、待批准数、已批准数、已安装数、成功执行数、失败执行数与到期拒绝数。

硬约束：批准记录与包摘要、脚本指纹必须原子绑定，执行与完成安装不得出现只更新一半的状态（并发/原子）；批准到期时刻与包状态必须随快照往返（快照/恢复）；执行时长与输出字节封顶，超限失败关闭（上限/预算）；同一包同一时刻只允许一次成功执行（幂等/顺序）。

请交回摘要变化但指纹相同时的批准核对结论、越界写入路径的拒绝结果，以及执行预算耗尽后的执行标记。

## 运行方式

```bash
go test ./...
```
