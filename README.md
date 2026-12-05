# batch61-go-safety-auth-15

模块路径：`gsb/batch61-go-safety-auth-15`
包名：`task`
实现文件：`identifier_quarantine_registry.go`
用例目录：`tests/`

## 题面

账号停用后，登录标识被新账号立即占用，旧账号的找回通道也被沿用；隔离期还没到时标识就被释放；同一个标识在不同书写形态下还能绕过隔离再次认证。审计记录显示，同一标识曾出现两个有效归属，旧代际签发的凭据在新归属建立后仍然可用。停用与释放之间的状态迁移没有统一期限，延长隔离时也出现按较早截止释放的情况，导致隔离记录形同虚设。需要在模块 `gsb/batch61-go-safety-auth-15` 的文件 `identifier_quarantine_registry.go` 中实现包名 `task`、核心类型 `IdentifierQuarantineRegistry` 的登录标识回收隔离：归属代际、隔离截止、释放与找回通道。

公开接口：NewIdentifierQuarantineRegistry(cfg QuarantineConfig) *IdentifierQuarantineRegistry；Config() QuarantineConfig；SetNow(now time.Time)；Claim(identifier, holder string) (Ownership, error)；Disable(identifier string) error；ExtendQuarantine(identifier string, until time.Time) error；Release(identifier string) (Ownership, error)；Authenticate(identifier string, generation int) error；BindRecovery(identifier, holder, channel string) error；Recover(identifier string) (RecoveryChannel, error)；State(identifier string) (IdentifierState, bool)；Stats() RegistryStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 标识与持有者必须非空；标识比较忽略大小写与全半角差异，变形后的同一标识按同一记录处理，不得借变形绕过隔离。
2. 空闲标识首次占用代际为 1；已被占用的标识再次占用返回 ErrIdentifierTaken，同一标识任一时刻只能有一个有效归属。归属记录必须保留历史持有者，历史用于审计但不能作为当前凭据。
3. Disable 只对当前有效归属生效，未知标识或已释放标识返回 ErrNotOwned；停用后进入隔离，隔离截止为停用时刻加配置期限。停用只对已归属状态生效，隔离中的标识再次停用返回 ErrNotOwned，原隔离截止保持不变。
4. 隔离期内占用返回 ErrQuarantined，不得自动续用，也不得跳过隔离直接换发新代际。
5. 隔离期内找回返回 ErrQuarantined，不得命中历史归属的找回通道。
6. 隔离期未到申请释放返回 ErrQuarantineActive；到期释放后代际递增为原代际加一，标识重新回到空闲状态。释放只能由隔离状态进入，未隔离的标识不能释放。
7. 隔离截止允许延长，同一标识多次延长时以最新截止为准，不取较早值。
8. 释放后标识可被新持有者占用，代际为递增后的值；旧代际凭据认证返回 ErrGenerationStale，代际必须为正，否则返回 ErrInvalidRequest；空闲标识认证返回 ErrNotOwned。
9. 释放后的新归属必须重新绑定找回通道；旧代际的找回通道不得随归属继承；非当前持有者绑定返回 ErrNotOwned。
10. 并发占用同一标识只能有一个成功，其余返回 ErrIdentifierTaken，代际只增加一次。
11. 快照必须保留归属、代际、隔离状态与截止、找回通道；恢复后隔离中的标识仍不可占用，已释放的代际不得回退；恢复后的统计计数必须与快照时刻一致；Stats 返回标识数、已归属数、隔离中数、可用数与成功找回数。
12. Restore 不接受空载荷或畸形载荷，返回 ErrBadSnapshot 且现有状态不变。

硬约束：同一标识的并发占用只能产生一个归属（并发/原子）；隔离期内的占用与找回必须失败关闭（状态边界）；快照往返后代际与隔离截止必须一致（快照/恢复）。

请交回隔离期前后占用与释放的代际结果、旧代际凭据的认证结论，以及并发占用同一标识的成功计数。

## 运行方式

```bash
go test ./...
```
