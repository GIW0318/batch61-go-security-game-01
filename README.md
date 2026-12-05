# batch61-go-safety-sys-02

模块路径：`gsb/batch61-go-safety-sys-02`
包名：`task`
实现文件：`immutable_flag_warden.go`
用例目录：`tests/`

## 题面

一个持续追加的日志文件被置为只追加属性后，仍有写句柄从文件开头覆盖了内容；另一个文件清除不可变标记后，原先打开的只读句柄立即可以改写，标志变更在审计记录里也找不到。文件属性标志、打开句柄和写入裁决没有落在同一个临界区里，需要在模块 gsb/batch61-go-safety-sys-02 的文件 immutable_flag_warden.go 中实现包名 task、核心类型 ImmutableFlagWarden 的索引节点标志管理。

公开接口：NewImmutableFlagWarden(cfg WardenConfig) *ImmutableFlagWarden；Config() WardenConfig；SetNow(now time.Time)；CreateNode(path string, kind NodeKind) error；SetFlag(path string, flag Flag, actor Actor) error；ClearFlag(path string, flag Flag, actor Actor) error；OpenHandle(path string, mode HandleMode) (HandleID, error)；CloseHandle(id HandleID) error；Write(path string, offset int64, data []byte) error；WriteHandle(id HandleID, offset int64, data []byte) error；Read(path string, offset int64, n int) ([]byte, error)；Truncate(path string, size int64) error；Rename(oldPath, newPath string) error；Remove(path string) error；Flags(path string) (FlagState, bool)；AuditLog() []AuditRecord；Stats() WardenStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 路径不能为空，父路径必须已存在且为目录；重复创建返回 ErrExists，节点类型非法返回 ErrInvalidRequest，父目录带不可变标志时拒绝创建。
2. SetFlag 只接受不可变与只追加两个标志；只追加只能置在普通文件上；调用方权限低于构造配置的置位要求时返回 ErrNeedPrivilege；权限足够时重复置位视为成功且不新增审计记录。
3. ClearFlag 要求更高权限；节点上仍有写或追加句柄时返回 ErrHandleOpen 并保持标志；权限足够时重复清除视为成功且不新增审计记录；清除标志只改变后续裁决，已经打开的只读句柄不会因此获得写入能力。
4. 不可变节点拒绝按路径写入、按句柄写入、截短、改名与删除，统一返回 ErrImmutable；读取与查询标志不受影响；新开写或追加句柄返回 ErrImmutable，只读句柄允许。
5. 只追加节点只接受偏移等于当前长度的写入，非尾部写入返回 ErrAppendOnly 且长度不变；截短、改名、删除一律拒绝；偏移等于长度的零长度写入视为成功且长度不变。
6. 普通文件按路径写入要求偏移落在零到当前长度之间，越界返回 ErrInvalidRequest；读取越过末尾同样拒绝；截短只允许减小，负值或增大返回 ErrInvalidRequest，等于当前长度视为成功。
7. 每个节点跟踪的句柄数受 MaxHandlesPerNode 限制，超出返回 ErrHandleLimit，非正上限表示不限制；关闭未知句柄返回 ErrBadHandle；句柄模式为只读时按句柄写入返回 ErrHandleMode。
8. 改名要求目标路径合法且父目录存在，目标已存在返回 ErrExists，同路径改名视为成功；改名后既有句柄跟随节点；带子项的目录不能改名，删除非空目录返回 ErrNotEmpty，仍有句柄的节点不能删除。
9. 不可变目录会拒绝在其下创建、改名与删除子项；读取其中已存在的子项或查询其标志不受影响。
10. 快照保留节点内容、两个标志、句柄编号与模式以及审计记录；恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变，构造配置不被快照覆盖。
11. 并发置位同一标志必须只产生一条审计记录且全部调用成功；并发打开句柄必须严格受上限约束；审计序号单调递增，时间取自模块时钟，统计返回节点个数、带标志节点个数、句柄数与审计条数。

硬约束：标志变更与句柄检查必须在同一临界区完成，并发置位与并发打开都不得产生重复审计或超出上限（并发/原子）；节点、标志、句柄与审计必须随快照完整往返，恢复失败不得破坏现有状态（快照/恢复）；每节点句柄数与授权层级由配置封顶，非正上限表示不限制（上限/预算）。

请交回两个标志组合下的写入与改名删除裁决、清除标志前后的句柄计数，以及一次快照往返后仍可关闭的句柄编号。

## 运行方式

```bash
go test ./...
```
