# batch61-go-safety-sys-01

模块路径：`gsb/batch61-go-safety-sys-01`
包名：`task`
实现文件：`project_disk_quota_warden.go`
用例目录：`tests/`

## 题面

项目目录的配额策略在数据块与索引节点两个维度上的用量开始分叉：数据块已到硬上限但索引节点仍可写入，宽限到期后的写入仍被放行，删除只占索引节点的项目后配额条目消失但用量仍被统计；跨项目变更归属时先加后减，异常路径上出现两处重复计数。模块 gsb/batch61-go-safety-sys-01 的文件 project_disk_quota_warden.go 需要实现包名 task、核心类型 ProjectDiskQuotaWarden，负责项目登记、两维用量与上限、软限宽限、预留与提交、跨项目转移、审计记录与快照。

公开接口：NewProjectDiskQuotaWarden(cfg QuotaConfig) *ProjectDiskQuotaWarden；Config() QuotaConfig；SetNow(now time.Time)；CreateProject(projectID string, limits QuotaLimits) error；SetLimits(projectID string, limits QuotaLimits) error；DisableProject(projectID string) error；EnableProject(projectID string) error；Reserve(projectID string, blocks, inodes int64) (QuotaReservation, error)；Commit(reservationID string) error；Cancel(reservationID string) error；Transfer(fromProjectID, toProjectID string, blocks, inodes int64) error；DeleteProject(projectID string) error；Lookup(projectID string) (ProjectQuota, bool)；AuditLog() []QuotaChange；Stats() QuotaStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. 项目标识为空返回 ErrInvalidRequest；软限不得高于硬限，硬限必须为正，软限不得为负；重复项目返回 ErrProjectExists；项目数受配置上限约束，超限返回 ErrProjectLimit。
2. 修改上限时，新硬限低于已用加预留的任一维度返回 ErrQuotaExceeded，原上限保持不变；合法修改后软限宽限按新上限重算。
3. 预留同时检查数据块与索引节点的投影用量；数量为负或两维都为零返回 ErrInvalidRequest；已停用项目返回 ErrProjectDisabled。
4. 任一维度超过硬限返回 ErrQuotaExceeded，不创建预留、不改变用量与统计；硬限检查使用已用加预留再加本次数量。
5. 投影用量超过软限即开启固定时长的宽限窗口；宽限截止前仍可预留，截止时刻及之后软限按硬限执行并返回 ErrQuotaExceeded；截止瞬间按已到期处理。
6. 已用加预留的任一维度回落到软限及以下时清除宽限标记与截止时刻。
7. 提交把预留数量转入已用并释放预留，两维同步完成；取消只释放预留；重复提交或取消已关闭的预留返回 ErrReservationClosed。
8. 停用项目只阻止新预留，已提交用量与预留保持不变；重新启用后恢复预留能力。
9. 跨项目转移可同时转移两维用量，来源已用不足返回 ErrInsufficientUsage，目标超过硬限或宽限已过返回 ErrQuotaExceeded；成功时追加一条含类型、来源、目标、两维数量与逻辑时刻的审计记录。
10. 转移在同一事务内扣减来源并增加目标，不得出现只完成一个维度的中间状态，成功与失败后的两维总量都必须守恒。
11. 删除只允许用于已用与预留均为零的项目；任一维度仍有占用返回 ErrProjectInUse 并保留条目，只占索引节点的项目同样不得删除。
12. 快照保留项目、两维上限、已用与预留、宽限截止、预留状态、审计记录与预留编号；恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变。

硬约束：同一项目的预留与提交必须原子结算，并发预留不得突破硬限（并发/原子）；宽限截止、两维用量、预留与审计必须随快照往返（快照/恢复）；项目数与单项目两维上限封顶，超限失败关闭（上限/预算）；审计记录按发生顺序追加，同一输入得到相同用量与相同记录（确定性/顺序）。

请交回宽限到期前后同一预留的判定、跨项目转移后的两维总量，以及删除仅剩索引节点占用项目时的结论。

## 运行方式

```bash
go test ./...
```
