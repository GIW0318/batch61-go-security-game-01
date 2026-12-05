# batch61-go-safety-net-12

模块路径：`gsb/batch61-go-safety-net-12`
包名：`task`
实现文件：`snmp_usm_arbiter.go`
用例目录：`tests/`

## 题面

网络设备的认证引擎重启后，旧启动次数与旧时间窗的请求仍被接受；密钥代际推进后旧摘要仍能通过核对；未知用户与摘要错误返回了不同的外部结果，使请求方能够判断用户是否存在。模块 gsb/batch61-go-safety-net-12 的文件 snmp_usm_arbiter.go 需要实现包名 task、核心类型 SnmpUsmArbiter，负责引擎登记、用户本地化、启动次数与引擎时间维护、请求认证以及状态快照。

公开接口：NewSnmpUsmArbiter(cfg UsmConfig) *SnmpUsmArbiter；Config() UsmConfig；RegisterEngine(engineID string) error；AddUser(engineID, user, secret string) (int, error)；RotateUserKey(engineID, user string) (int, error)；RestartEngine(engineID string) (int, error)；AdvanceEngineTime(engineID string, seconds int64) (int64, error)；LookupUser(engineID, user string) (UsmUser, bool)；EngineState(engineID string) (UsmEngine, bool)；LocalizedDigest(engineID, user string) (string, error)；Authenticate(req UsmRequest) error；Stats() UsmStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. 引擎标识为空返回 ErrInvalidRequest；重复登记返回 ErrEngineExists；新引擎的启动次数为一、引擎时间为零。
2. 用户本地化要求引擎存在、用户名与密钥材料非空，否则返回对应错误；重复用户返回 ErrUserExists；每引擎用户数受配置上限约束，超限返回 ErrUserLimit。
3. 用户初始密钥代际为一；代际推进只增加当前用户的代际，旧代际摘要立即失效，推进次数计入统计。
4. 引擎重启把启动次数加一、引擎时间归零，并一次性作废旧时间窗；仍在用旧启动次数的请求返回 ErrBootMismatch，且不推进当前引擎时间。
5. 引擎时间只允许按正秒数前进，零或负值返回 ErrInvalidRequest；引擎时间水位单调不减。
6. 认证策略对请求的引擎标识与用户名做非空校验；未知引擎与未知用户都按统一拒绝结果返回，不暴露用户是否存在，也不通过错误码泄露用户状态。
7. 请求的启动次数必须等于当前启动次数，否则返回 ErrBootMismatch 并累计启动次数不符计数。
8. 请求的引擎时间与当前水位的偏差不得超过 TimeWindow；偏差等于窗口仍接受，超过窗口返回 ErrTimeWindow 并累计时间拒绝数。
9. 请求摘要必须等于当前代际的本地化凭据摘要；摘要不符返回 ErrUsmRejected，且不改变任何引擎状态。
10. 同一启动次数下的重复请求按同一结论处理，只增加接受计数，不推进引擎时间水位，也不改变用户代际。
11. 本地化摘要只对已知引擎与已知用户可求；引擎状态返回启动次数、引擎时间与用户数；统计返回引擎数、用户数与各类接受、拒绝计数。
12. 快照保留启动次数、引擎时间、用户、密钥代际、密钥材料与统计计数；恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变。

硬约束：启动次数提升与旧时间窗作废必须一步生效，重启期间不得有请求落在新旧窗口之间（并发/原子）；启动次数、引擎时间、用户代际与计数必须随快照往返（快照/恢复）；每引擎用户数封顶，超限失败关闭（上限/预算）；同一代际的本地化摘要在任何调用顺序下相同（确定性）。

请交回引擎重启前后同一请求的判定差异、旧密钥代际摘要的处理结论，以及用户上限耗尽时的拒绝计数。

## 运行方式

```bash
go test ./...
```
