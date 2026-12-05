# batch61-go-safety-auth-20

模块路径：`gsb/batch61-go-safety-auth-20`
包名：`task`
实现文件：`credential_acceptance_signal.go`
用例目录：`tests/`

## 题面

依赖方下发可接受凭据清单后，认证器把其他依赖方的凭据一起清掉；旧代际的清单覆盖了新代际；用户句柄不符的信号被当成空清单继续处理。这些现象让本地凭据集合与依赖方的可用集合长期不一致。需要在模块 `gsb/batch61-go-safety-auth-20` 的文件 `credential_acceptance_signal.go` 中实现包名 `task`、核心类型 `CredentialAcceptanceSignal` 的可接受凭据同步：用户句柄校验、依赖方边界、代际单调与原子清理。

公开接口：NewCredentialAcceptanceSignal(cfg AcceptanceConfig) *CredentialAcceptanceSignal；Config() AcceptanceConfig；RegisterHandle(handle string) error；AddCredential(relyingParty, credentialID string) error；SetProtection(relyingParty, credentialID string, protected bool) error；ApplySignal(sig AcceptanceSignal) (SignalResult, error)；Lookup(relyingParty string) ([]AuthenticatorCredential, error)；Generation(relyingParty string) int；Stats() AcceptanceStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 用户句柄必须非空；首次登记后再次登记同一句柄视为成功，登记不同句柄返回 ErrHandleExists。
2. AddCredential 要求句柄已登记、依赖方与凭据标识非空；同一依赖方重复凭据返回 ErrCredentialExists，不同依赖方可以使用相同凭据标识。
3. 每个依赖方的凭据数受 MaxCredentialsPerParty 限制，超限返回 ErrCredentialBudget；凭据默认不受本地策略保护。
4. ApplySignal 要求用户句柄、依赖方非空，代际从 1 开始，清单中不得有重复凭据标识；不满足返回 ErrInvalidRequest 且不改变任何状态。
5. 信号中的用户句柄与本地句柄不一致时，整条信号忽略并返回未应用结论，不报错也不清理任何凭据。
6. 信号代际不大于当前代际时返回旧代际结论，不改变本地凭据集合；只有更大代际才应用。
7. 应用信号时只清理该依赖方名下不在清单中的本地凭据，其他依赖方的凭据必须原样保留。
8. 清单中仍然存在的本地凭据必须保留；清单里出现但本地没有的凭据标识不得凭空创建。
9. 空清单表示该依赖方没有可用凭据，应清理该依赖方的全部本地凭据，而不是把信号当成无效。
10. 受本地策略保护的凭据在清理时必须跳过，即使它不在清单中；受保护的凭据不得被删除。
11. 成功的信号把该依赖方代际推进到信号代际，并返回应用结论、移除数与保留数；Stats 返回依赖方数、凭据数、受保护数、应用数、旧代际数、忽略数与累计移除数，统计在信号应用后立即反映本地集合的变化；Lookup 对未知依赖方返回空集合，Generation 返回 0。
12. 快照保留用户句柄、本地凭据、保护标记、各依赖方代际与统计；恢复后旧代际信号仍不得覆盖；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变。

硬约束：应用信号必须原子完成，清理中途失败不得留下半清理状态（并发/原子）；代际只增不减，旧代际不得覆盖新代际（幂等/顺序）；清理范围只限信号所属依赖方，跨依赖方凭据不受影响（归属隔离）；同一信号在并发提交下只能应用一次（并发/原子）。

请交回两个依赖方同时存在时清理前后的凭据差异、旧代际信号被拒后的代际值，以及权威清单与本地集合不一致时的保留结果。

## 运行方式

```bash
go test ./...
```
