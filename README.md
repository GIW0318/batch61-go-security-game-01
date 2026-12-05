# batch61-go-safety-sys-08

模块路径：`gsb/batch61-go-safety-sys-08`
包名：`task`
实现文件：`credential_drop_sequencer.go`
用例目录：`tests/`

## 题面

进程降权在步骤边界上出现回退：补充组尚未清空就切换了用户标识，降权完成后又能把用户标识改回零；同一进程的两条执行路径同时降权，两条都报告成功，步骤状态却只前进了一次；补充组数量很大时，清空顺序与记录对不上。范围是 gsb/batch61-go-safety-sys-08 的 credential_drop_sequencer.go，核心类型 CredentialDropSequencer，负责初始凭据登记、补充组清空、组标识切换、用户标识切换与不可逆标记。

公开接口：NewCredentialDropSequencer(cfg DropConfig) *CredentialDropSequencer；Config() DropConfig；SetNow(now time.Time)；Start(uid, gid int, groups []int) error；ClearSupplementary(groups []int) (DropProgress, error)；SwitchGroup(gid int) (DropProgress, error)；SwitchUser(uid int) (DropProgress, error)；RestoreUser(uid int) (DropProgress, error)；State() DropState；AuditLog() []DropEvent；Stats() DropStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. Start 只能在未开始时调用一次；初始用户标识必须为零，否则返回 ErrPrivilegeMissing；组标识不得为负，补充组不得含重复项，重复 Start 返回 ErrInvalidState。
2. ClearSupplementary 只能在初始步骤调用；降权顺序固定为先清空补充组、再切换组标识、最后切换用户标识，跳步或逆序返回 ErrOutOfOrder。
3. 补充组按传入顺序保存，出现重复标识返回 ErrInvalidRequest；超过配置上限时只保留前若干个，并记录裁剪数量；非正上限表示不限制。
4. ClearSupplementary 成功后步骤前进到补充组已清空，再次调用返回 ErrOutOfOrder；失败不改变步骤与组集合。
5. SwitchGroup 要求补充组已清空且当前仍具备切换特权；组标识必须为正，零或负返回 ErrInvalidRequest；成功后步骤推进到组标识已降。
6. SwitchGroup 只能成功一次；在已切换组标识后再次调用返回 ErrAlreadyDropped，步骤与已保存的组标识不变。
7. SwitchUser 要求组标识已降；在补充组已清空但组标识未降时调用返回 ErrOutOfOrder，并留下一条拒绝审计记录。
8. SwitchUser 的用户标识必须为正；成功后步骤进入不可逆终态，保存已切换的用户标识并置不可逆标记。
9. 进入不可逆终态后，再次调用 SwitchUser、SwitchGroup、ClearSupplementary 或 RestoreUser 都返回 ErrIrreversible；RestoreUser 请求零用户标识同样被拒绝，步骤状态保持不变。
10. 清空补充组、切组标识、切用户标识每次成功推进与每次拒绝都要写审计记录，序号连续且使用模块时钟；同一进程的并发降权只能有一个调用成功，其余调用按当前步骤返回 ErrAlreadyDropped 或 ErrOutOfOrder。
11. State 报告步骤名称、当前用户标识、当前组标识、补充组数量、已保存用户标识与不可逆标记；Stats 报告已完成步骤数、拒绝次数与审计条数。
12. 快照保留步骤、用户与组标识、补充组集合、已保存用户标识、不可逆标记与审计记录；恢复后不得把已保存用户标识改回零，空载荷或不可识别载荷返回 ErrBadSnapshot 且现有状态不变。

硬约束：降权步骤不可跳步、不可逆序（顺序）；同一进程的并发降权只允许一个成功（并发/原子）；已切换的用户标识与不可逆标记必须随快照往返，恢复后不得回到零（快照/恢复）；补充组数量受配置上限约束，裁剪只发生在清空步骤（上限/预算）。

请交回一次跳步被拒的步骤状态、一次成功降权后的不可逆标记，以及快照恢复后的步骤与用户标识核对；不得改动随附检查、跳过或按固定输入写死，只做本地实现且仅依赖标准库。

## 运行方式

```bash
go test ./...
```
