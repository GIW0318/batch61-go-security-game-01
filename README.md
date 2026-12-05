# batch61-go-safety-auth-17

模块路径：`gsb/batch61-go-safety-auth-17`
包名：`task`
实现文件：`ntlm_relay_guard.go`
用例目录：`tests/`

## 题面

中继场景下，认证消息没有携带完整性校验，服务仍按旧版兼容放行；目标服务名用短名提交，登记表里只有完全限定名却能通过；同一个挑战被第二个认证消息重复使用，也没有被丢弃。这些现象使服务无法确认认证消息确实发往登记过的目标。需要在模块 `gsb/batch61-go-safety-auth-17` 的文件 `ntlm_relay_guard.go` 中实现包名 `task`、核心类型 `NtlmRelayGuard` 的中继防护：协商、挑战、认证消息三项校验与一次性挑战。

公开接口：NewNtlmRelayGuard(cfg RelayConfig) *NtlmRelayGuard；Config() RelayConfig；SetNow(now time.Time)；RegisterTarget(name string) error；RegisteredTargets() []string；StartNegotiation(peerID string) (Negotiation, error)；IssueChallenge(negotiationID, targetName string) (Challenge, error)；Authenticate(msg AuthMessage) (Verdict, error)；LookupChallenge(challengeID string) (Challenge, bool)；Stats() RelayStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 目标名、对端标识、协商标识与挑战标识都必须非空；空值返回 ErrInvalidRequest，不得创建协商或挑战。
2. 目标服务名按登记表精确比对，登记重复返回 ErrTargetExists，未登记返回 ErrTargetUnknown，登记数量受 MaxTargets 限制，超限返回 ErrTargetBudget；RegisteredTargets 按字典序返回。
3. StartNegotiation 为每个对端生成单调递增的协商标识，并记录创建时刻；对端标识为空时拒绝。
4. IssueChallenge 要求协商存在，且一个协商只能签发一个挑战；重复签发返回 ErrChallengeIssued；挑战记录目标名、对端与签发时刻。
5. Authenticate 要求挑战存在，未知挑战返回 ErrChallengeUnknown；认证消息中的对端必须与挑战一致，否则返回对端不匹配结论。
6. 认证消息的目标名必须与挑战记录的目标名精确相等，否则返回目标不匹配结论；不做任何别名或后缀补全。
7. 完整性校验值缺失时直接返回完整性缺失结论，不按旧版兼容放行。
8. 通道摘要缺失时返回通道摘要缺失结论；通道摘要存在但传输层绑定数据为空时按绑定不匹配拒绝，不得视为通过。
9. 三项校验全部满足才返回接受结论；接受后挑战标记为已使用，统计里计入接受。
10. 挑战一经使用，后续认证消息返回挑战已使用结论并计入重放；挑战使用标记必须原子提交。
11. 快照保留目标登记表、协商、挑战及其使用标记、计数器与时钟设置；恢复后新协商标识继续递增，不得复用旧标识。
12. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有目标与挑战不变；Config 返回构造配置。

硬约束：挑战是一次性的，标记使用与统计更新必须原子完成，并发提交同一挑战只能有一个接受（并发/原子）；挑战使用后任何后续消息都按重放处理，重复拒绝不得改变结论（幂等/顺序）；目标名只按登记值精确匹配，不接受别名通配（确定性）；快照往返保留目标、挑战与使用标记，恢复后标识继续递增（快照/恢复）。

请交回缺少完整性校验与缺少通道摘要两种消息的结论、目标名与对端不匹配时的拒绝原因，以及快照恢复后新协商标识的起点。结果只由内存状态与注入时钟决定。

## 运行方式

```bash
go test ./...
```
