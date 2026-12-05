# batch61-go-safety-net-02

模块路径：`gsb/batch61-go-safety-net-02`
包名：`task`
实现文件：`snmpv3_usm_window.go`
用例目录：`tests/`

## 题面

权威引擎的引导计数前进后，携带旧时间值的请求仍被接受；引擎标识已经替换，按旧引擎登记的用户凭据却还能通过认证；时间值正好落在窗口两侧时，判定前后不一致。范围是 `gsb/batch61-go-safety-net-02` 的 `snmpv3_usm_window.go`，包名 `task`，核心类型 `Snmpv3UsmWindow`，负责权威引擎记录、用户认证参数、时间窗判定与引导计数迁移。所有判定只依赖显式推进的引擎时间，不依赖真实时钟。

公开接口：
NewSnmpv3UsmWindow(cfg UsmConfig) *Snmpv3UsmWindow
Config() UsmConfig
StartEngine(engineID string, boots int) error
NextBoot(boots int) error
Advance(seconds uint32) (uint32, error)
Engine() EngineRecord
AddUser(user UsmUser) error
RemoveUser(name string) error
LookupUser(name string) (UsmUser, bool)
Authenticate(req UsmRequest) (UsmResult, error)
Stats() UsmStats
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. 引擎标识必须非空，引导计数不得小于一；首次启动后引擎时间为零，用户数为零。
2. 同一引擎重复启动且引导计数相同视为成功；更大的引导计数把时间基准清零；更小的引导计数返回 ErrBootsRollback。
3. NextBoot 只接受严格更大的引导计数，相等或更小返回 ErrBootsRollback，且不得改动现有时间基准。
4. Advance 要求引擎已经启动，否则返回 ErrEngineNotReady；非负增量按值累加并返回新的引擎时间。
5. AddUser 要求引擎已经启动、用户名非空、认证协议只能是 MD5、SHA1、SHA256，加密协议只能是 NONE、DES、AES128；重复用户名返回 ErrUserExists，达到 MaxUsers 返回 ErrUserBudget。
6. RemoveUser 对未知用户返回 ErrUserNotFound；LookupUser 返回用户记录与是否存在，用户记录必须带登记时的引擎标识；用户表按用户名唯一，删除后可以重新登记。
7. Authenticate 按固定顺序判定：先确认用户存在，再比对引擎标识，再比对引导计数，再核对时间窗，最后核对认证与加密参数；前面一步失败就不再进入下一步。
8. 请求时间与引擎时间的绝对差达到或超过 TimeWindow 时返回 ErrNotInWindow；时间值恰好落在窗口边界时按不新鲜拒绝。
9. 引导计数与当前值不一致时返回 ErrNotFresh；引擎标识一旦替换，按旧引擎登记的用户记录不得再通过认证。
10. 引导计数回退时返回错误并保持原时间基准，不得把时间基准重置为更低值；认证成功返回用户名、引擎标识、引导计数、时间与接受标记；认证结果只记录逻辑时间值，不写真实时间。
11. Stats 返回用户数、校验次数、接受数、拒绝数、引导计数和引擎时间；快照必须保留引擎标识、引导计数、时间基准、用户记录与计数器，恢复后可以继续认证，恢复后的计数器从原值继续累加；Restore 拒绝空载荷或无法识别的载荷并保持现有状态。

硬约束：引导计数只增不减，引擎时间只按显式增量前进（确定性）；用户记录绑定登记时的引擎标识，替换引擎后旧记录失败关闭（顺序/归属）；MaxUsers 达到上限必须拒绝新增并保持用户表不变（上限/预算）；引擎、用户与计数器必须随快照往返，坏快照不得破坏现有状态（快照/恢复）。

请交回旧引导计数请求的拒绝结果、窗口边缘的判定结论，以及引擎替换后旧用户的认证结果。

## 运行方式

```bash
go test ./...
```
