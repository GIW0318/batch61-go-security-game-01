# batch61-go-safety-auth-05

模块路径：`gsb/batch61-go-safety-auth-05`
包名：`task`
实现文件：`kerberos_preauth_negotiator.go`
用例目录：`tests/`

## 题面

初始认证的预认证协商在同一凭据请求上出现三类异常：请求方提交了服务端清单之外的方法，协商却退回无预认证路径并签发了凭据；时间戳恰好落在允许偏移边界时被接受；两条并发提交同时进入校验，各自拿到凭据。这些问题使服务端无法确认预认证是否按服务端给出的方法完成，也无法确认同一时间戳是否只被使用一次。需要在模块 gsb/batch61-go-safety-auth-05 的文件 kerberos_preauth_negotiator.go 中实现包名 task、核心类型 KerberosPreauthNegotiator 的预认证协商：打开上下文、下发方法清单、按最高强度选择、校验时间戳偏移与重放窗口、关闭上下文。

公开接口：NewKerberosPreauthNegotiator(cfg PreauthConfig) *KerberosPreauthNegotiator；Config() PreauthConfig；SetNow(now time.Time)；Now() time.Time；Begin(requestID, clientID string) (PreauthContext, error)；Submit(requestID, clientID string, method PreauthMethod, timestamp int64) (PreauthResult, error)；InspectContext(requestID string) (PreauthContext, bool)；Abort(requestID string) error；PruneReplay() int；Stats() PreauthStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：1) 打开上下文时请求标识或请求方标识为空返回 ErrInvalidRequest；尚未注入时钟、方法清单为空、允许偏移不为正或重放窗口不为正时也返回 ErrInvalidRequest。2) 同一请求标识重复打开返回 ErrRequestExists；已关闭的请求标识仍占用该标识，不得被重新打开。3) 上下文下发的方法清单去重后按强度从高到低排列，最高强度单独记录，状态为待提交；待处理上下文数受 MaxPendingContexts 限制，达到上限返回 ErrContextBudget 且不落记录，非正上限表示不限制。4) 提交时请求标识或请求方标识为空返回 ErrInvalidRequest；上下文不存在返回 ErrContextNotFound；上下文已关闭返回 ErrContextClosed。5) 提交的请求方标识与上下文绑定的请求方不一致时返回 ErrContextOwnerMismatch，上下文保持待提交，不得被另一请求接管。6) 提交的方法不在服务端下发的清单中时必须返回 ErrMethodNotOffered，上下文转为已拒绝且不签发凭据，不得退回无预认证路径。7) 提交的方法在清单中但弱于最高强度时返回 ErrWeakMethod，上下文转为已拒绝。8) 时间戳必须严格落在注入时刻的前后允许偏移之内；超出偏移或恰好落在偏移边界时返回 ErrTimestampOutOfWindow，上下文转为已拒绝。9) 被接受的时间戳按接受时刻进入重放窗口；同一时间戳值在窗口内再次提交返回 ErrReplayDetected；PruneReplay 清理已过窗口的条目并返回数量，清理后同一值可以再次使用。10) 提交成功后上下文转为已验证，记录所选方法并签发非空且可复现的凭据；已验证、已拒绝或已中止的上下文不得再次提交。11) Abort 只能关闭待提交上下文并返回成功；对已验证或已拒绝上下文返回 ErrContextClosed；不存在的上下文返回 ErrContextNotFound；空标识返回 ErrInvalidRequest。12) Stats 统计待提交、已验证、已拒绝、已中止、上下文总数、重放条目与已签发凭据数；快照保留配置、注入时刻、全部上下文与重放条目，恢复后同一时间戳仍被识别为重放；Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有内容不变。

硬约束：上下文与请求标识绑定，同一上下文只能有一次提交进入校验，并发提交只有一个能继续（并发/原子）；时间戳必须在严格窗口内且同一值在窗口内只接受一次（幂等/顺序）；只能从服务端清单中选择最高强度方法（确定性）；待处理上下文受上限约束，超限必须失败关闭（上限/预算）。请交回清单外方法提交后的上下文状态、偏移边界上的时间戳结论，以及同一时间戳第二次进入协商时的重放结论。

## 运行方式

```bash
go test ./...
```
