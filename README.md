# batch61-go-safety-net-08

模块路径：`gsb/batch61-go-safety-net-08`
包名：`task`
实现文件：`hsts_policy_arbiter.go`
用例目录：`tests/`

## 题面

防护策略存储在两类边界上出现反向行为：预置主机收到归零策略头后策略被直接清除，下一次访问退回明文；父域登记了包含子域的长时间策略后，子域自己的短策略头把继承关系整体取消；并发写入同一主机时，两个写入者都报告成功，最终记录却对不上其中任何一次。需要在模块 `gsb/batch61-go-safety-net-08` 的文件 `hsts_policy_arbiter.go` 中实现包名 `task`、核心类型 `HstsPolicyArbiter` 的主机级策略存储：策略写入、预置登记、子域继承、到期清理与快照恢复。

公开接口：NewHstsPolicyArbiter(cfg HstsConfig) *HstsPolicyArbiter；Config() HstsConfig；SetNow(now time.Time)；Apply(host string, header PolicyHeader, expectedGeneration int) (PolicyDecision, error)；Preload(host string) error；Lookup(host string) (HostPolicy, bool)；Effective(host string) (HostPolicy, bool)；Clear(host string, expectedGeneration int) error；Expire() int；Hosts() []string；Stats() HstsStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 主机名归一化为小写并去掉末尾点，空值或含空白返回 ErrInvalidRequest；策略头时长不得为负，否则返回 ErrInvalidRequest。
2. Apply 使用期望代际做并发保护：期望 0 表示只允许新建，已有记录返回 ErrStaleGeneration；期望等于当前代际才写入，成功时返回已生效标记并把代际加一。
3. 时长大于 0 的策略按写入时刻起算到期时刻，同时保存包含子域标记与预置标记；写入时刻与到期时刻都必须记录；时段被缩短时也从写入时刻重新起算，不回溯到旧的起算点。
4. 时长等于 0 表示归零：预置主机上的归零被拒绝并保留原策略；被父域包含子域策略覆盖的主机上的归零同样被拒绝，原记录不变。
5. 预置主机由 Preload 登记，默认包含子域并使用配置中的预置时长；重复预置视为成功，已有时长低于预置时长时提升到预置时长。
6. 包含子域标记生效后，子域查询必须继承父域策略；父域未设置该标记时不继承。
7. 子域自己的策略头不能取消父域的包含子域覆盖，也不能把继承到期时刻缩短到早于父域。
8. Lookup 只返回当前时刻仍有效的精确主机策略；到期记录不再返回，Expire 清理到期记录并返回数量。
9. 策略到期后子域不得继续继承父域记录。
10. Clear 显式清除普通主机策略，成功后返回 nil；预置主机不可清除并返回 ErrPreloadProtected；未知主机返回 ErrPolicyNotFound。
11. Hosts 按字典序返回记录主机；Stats 返回记录数、预置数、有效数与到期数。
12. 快照保留配置、当前时刻与全部策略记录；恢复后到期判断继续，空载荷或不可识别载荷返回 ErrBadSnapshot 且现有状态不变。

硬约束：同一主机的并发写入只有一个按期望代际成功（并发/原子）；有效时长只能被显式归零或到期清除，不因一次被拒绝的写入而缩短（幂等/顺序）；子域是否继承只由父域的包含子域标记与当前时刻决定（确定性/顺序）；快照恢复不得丢失预置标记或把到期时刻后移（快照/恢复）。

请交回父域与子域的继承查询结果、并发写入的胜负计数，以及快照恢复后的到期时刻核对；不得改动随附检查、跳过或按固定输入写死，只做本地实现且仅依赖标准库。

## 运行方式

```bash
go test ./...
```
