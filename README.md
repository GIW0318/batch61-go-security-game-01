# batch61-go-safety-sys-07

模块路径：`gsb/batch61-go-safety-sys-07`
包名：`task`
实现文件：`tty_injection_guard.go`
用例目录：`tests/`

## 题面

控制终端上的注入请求出现归属错乱：会话首领已经切换到另一个终端，旧终端上的注入仍然成功；后台进程组发出的注入被当成合法请求，直接写进终端输入；同一终端被多个进程连续注入时，预算读数在并发下变成负数。范围是 gsb/batch61-go-safety-sys-07 的 tty_injection_guard.go，核心类型 TtyInjectionGuard，负责会话登记、终端归属、前台进程组切换和注入裁决。

公开接口：NewTtyInjectionGuard(cfg TtyConfig) *TtyInjectionGuard；Config() TtyConfig；SetNow(now time.Time)；CreateSession(sessionID, leaderPID string) error；EndSession(sessionID string) error；CreateTerminal(terminalID string, budget int) error；AttachTerminal(sessionID, terminalID string) error；DetachTerminal(sessionID string) error；SetForegroundGroup(terminalID, sessionID, groupID string) error；Inject(terminalID, sessionID, groupID, payload string) (InjectionReceipt, error)；TerminalState(terminalID string) (TerminalInfo, bool)；RemainingBudget(terminalID string) (int, bool)；AuditLog() []TtyEvent；Stats() TtyStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 会话标识与首领标识都必须非空，空值返回 ErrInvalidRequest；重复创建同一会话返回 ErrSessionExists；结束未知会话返回 ErrSessionNotFound。
2. 终端标识必须非空且请求预算为正，否则返回 ErrInvalidRequest；重复创建同一终端返回 ErrTerminalExists；配置上限为正时，实际预算取请求值与上限的较小者，剩余预算按实际预算起算。
3. AttachTerminal 只接受无主终端；终端已有其他归属返回 ErrTerminalOwned；同一会话再次挂接同一终端视为成功，挂接第二个终端返回 ErrSessionHasTerminal；会话或终端不存在分别返回 ErrSessionNotFound 与 ErrTerminalNotFound。
4. 首次挂接成功与交还终端各推进一次终端代际，重复挂接同一归属不改变代际；挂接成功时终端归属该会话、前台组清空；同一终端要转给其他会话必须先解除归属，不允许直接覆盖。
5. SetForegroundGroup 只能由终端归属会话调用，非归属会话返回 ErrNotOwner；组标识为空返回 ErrInvalidRequest；切换后终端状态里的前台组立即变为新组，旧组不再具备前台身份。
6. Inject 要求终端存在且已有归属；无主终端返回 ErrTerminalUnowned，调用会话与归属不一致返回 ErrNotOwner，载荷为空返回 ErrInvalidRequest。
7. 只有与终端同会话且属于当前前台进程组的调用者才能注入；不属于当前前台组的请求被拒绝并计入拒绝次数，不扣减预算。
8. 每次允许的注入按终端扣减一份预算并递增该终端的注入序号，回执带注入时刻；预算为零返回 ErrBudgetExhausted，剩余值不得变成负数；被拒绝的请求不改变预算与序号。
9. DetachTerminal 让会话交还终端，终端进入无主态并清空前台组，剩余预算与注入序号保留；会话没有终端时返回 ErrNoTerminal。
10. 会话首领退出后其终端不再属于任何会话，后续注入按无主终端处理；同一进程组的多个并发注入共享该终端预算，只按成功次数扣减，序号不得重复。
11. 快照保留会话首领、终端归属、前台组、实际预算、剩余预算、注入序号与审计记录；恢复后继续递减，空载荷或不可识别载荷返回 ErrBadSnapshot 且现有状态不变。
12. 审计记录按发生顺序编号，允许的注入、被拒绝的注入、挂接、交还与前台组切换都要各留一条，记录里包含终端、会话、进程组与动作；Stats 报告会话数、终端数、已归属终端数、注入次数、拒绝次数与审计条数。

硬约束：前台进程组切换与注入权收回必须在同一临界区内完成（并发/原子）；终端归属、预算余额与注入序号必须随快照往返（快照/恢复）；每终端预算为硬上限，被拒绝的请求不得扣减（上限/预算）；同一终端同一时刻只允许一个归属会话，状态判断必须确定（确定性）。

请交回一次前台组切换前后的注入结论、一次交还与重新挂接后的预算读数，以及达到预算上限时的拒绝计数；不得改动随附检查、跳过或按固定输入写死，只做本地实现且仅依赖标准库。

## 运行方式

```bash
go test ./...
```
