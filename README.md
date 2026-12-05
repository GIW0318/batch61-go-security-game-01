# batch61-go-safety-sys-12

模块路径：`gsb/batch61-go-safety-sys-12`
包名：`task`
实现文件：`fuse_mount_gate.go`
用例目录：`tests/`

## 题面

非特权挂载接入后，同一调用者在同一挂载点上重复挂载，旧记录没有被拒绝；卸载之后，先前交给守护进程的设备描述符仍能继续下发请求；开关关闭时，已经有对外可见的挂载继续生效，挂载之间没有形成隔离；挂载点经过符号链接后还绕过了白名单。审计记录里，挂载时刻、真实路径与挂载代际对不上，无法判断一条描述符属于哪一次挂载。需要在模块 `gsb/batch61-go-safety-sys-12` 的文件 `fuse_mount_gate.go` 中实现包名 `task`、核心类型 `FuseMountGate` 的挂载闸门：白名单根、符号链接、挂载记录、代际与快照。

公开接口：NewFuseMountGate(cfg FuseConfig) *FuseMountGate；Config() FuseConfig；SetNow(now time.Time)；SetAllowOther(enabled bool) error；AllowOther() bool；AddAllowedRoot(root string) error；RemoveAllowedRoot(root string) error；RegisterLink(link, target string) error；Mount(req MountRequest) (MountRecord, error)；Unmount(mountID string) error；Lookup(mountID string) (MountRecord, bool)；DeviceRequest(mountPoint string, generation int) error；Generation(mountPoint string) (int, bool)；Stats() MountStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 调用者与挂载点必须非空且挂载点为绝对路径，根目录必须是非空绝对路径，空值或非绝对路径返回 ErrInvalidRequest；重复根返回 ErrRootExists，删除不存在的根返回 ErrRootUnknown。
2. 挂载点先按已登记的符号链接解析成真实路径，再与白名单根比较；真实路径必须等于某个根或位于其后代，否则返回 ErrMountDenied。
3. 路径深度按真实路径的目录段数计算，超过 MaxPathDepth 返回 ErrDepthLimit；上限非正表示不限制。
4. 请求开启 allow_other 时，全局开关必须已开启且真实路径位于 AllowOtherRoot 之下，否则返回 ErrAllowOtherDenied；开关状态在挂载时写入记录，之后切换开关不改变已写入的记录。
5. 同一调用者的活动挂载数受 MaxMountsPerCaller 限制，达到上限返回 ErrMountLimit；非正表示不限制。
6. 同一真实路径已有活动挂载时，再次挂载返回 ErrMountExists，不得替换原记录。
7. 挂载成功返回带唯一标识、调用者、挂载点、真实路径、代号、挂载时刻与活动标记的记录；代号从 1 开始，挂载成功与代号登记必须同时完成。
8. Unmount 只接受活动挂载；未知或已卸载标识返回 ErrMountNotFound；卸载成功后把该挂载点的代号加一，并把记录转为非活动。
9. DeviceRequest 只接受与当前活动挂载代号一致的请求；代号不符、挂载已卸载或挂载点没有活动挂载一律返回 ErrGenerationStale，并且不得因此重建挂载。
10. 删除白名单根只影响之后的挂载，已有挂载保持可用；Lookup 能查回非活动记录及其代号。
11. 快照保留白名单根、符号链接、全局开关、全部挂载记录与各挂载点代号；恢复后下一次挂载必须从恢复出的代号继续，旧描述符仍然失效。
12. Restore 不接受空载荷或畸形载荷，返回 ErrBadSnapshot 且现有状态不变；Stats 返回挂载总数、活动挂载数、allow_other 挂载数、根数、链接数、拒绝数与代号推进次数。

硬约束：同一挂载点的并发挂载只能成功一次，上限判定与记录写入不可分割（并发/原子）；代号、开关与挂载记录必须随快照往返，恢复后旧描述符不得复活（快照/恢复）；每个调用者的活动挂载数与路径深度都必须失败关闭（上限/预算）。

请交回符号链接挂载点的裁决结果、卸载前后同一描述符的请求结论，以及并发挂载同一挂载点的成功计数。

## 运行方式

```bash
go test ./...
```
