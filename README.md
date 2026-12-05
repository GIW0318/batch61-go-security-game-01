# batch61-go-safety-sys-06

模块路径：`gsb/batch61-go-safety-sys-06`
包名：`task`
实现文件：`device_node_admission.go`
用例目录：`tests/`

## 题面

一个字符设备白名单项被块设备创建请求命中，节点被建立后才在下游暴露类型不符；嵌套命名空间用父区间的设备号通过了准入；白名单收紧后已有节点仍留在原处，新的请求却继续被放行。用户命名空间隔离、设备号白名单与请求裁决没有落在同一套状态里，需要在模块 gsb/batch61-go-safety-sys-06 的文件 device_node_admission.go 中实现包名 task、核心类型 DeviceNodeAdmission 的设备节点准入。

公开接口：NewDeviceNodeAdmission(cfg AdmissionConfig) *DeviceNodeAdmission；Config() AdmissionConfig；SetNow(now time.Time)；DeclareNamespace(spec NamespaceSpec) error；Namespace(id string) (NamespaceInfo, bool)；UpdateWhitelist(ranges []DeviceRange) (int, error)；Whitelist() (int, []DeviceRange)；Submit(req CreateRequest) (Decision, error)；SubmitBatch(reqs []CreateRequest) ([]Decision, error)；DeleteNode(path string) error；Nodes() []DeviceNode；Stats() AdmissionStats；AuditLog() []AdmissionEvent；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. DeclareNamespace 要求命名空间标识非空且不重复；设备号区间要求主次号下限不大于上限且非负；父命名空间必须已存在；子命名空间的区间必须是父区间的子集，否则返回 ErrInvalidRequest。
2. UpdateWhitelist 校验每条区间后整表替换并递增代际；非法区间返回 ErrInvalidRequest 且保留原表；Whitelist 返回代际与副本。
3. Submit 要求请求号、路径非空，主次号非负、设备种类合法，否则返回 ErrInvalidRequest；同一请求号再次提交必须返回第一次的结论与序号，不重新裁决。
4. 裁决顺序固定为：命名空间未知、命名空间停用、白名单未覆盖、命名空间未拥有、路径已存在、每命名空间节点个数超限；命中即给出对应拒绝原因。
5. 白名单与归属都按设备种类和设备号区间匹配；字符设备条目不能放行同主号的块设备请求。
6. 嵌套命名空间只拥有声明时给出的子区间，请求父区间中不属于自己的设备号必须拒绝。
7. 允许的请求建立设备节点并记录种类、主次号与权限；节点按路径排序；DeleteNode 对不存在路径返回 ErrNodeNotFound，空路径返回 ErrInvalidRequest。
8. 路径已存在时只有同一命名空间的替换请求可以继续，替换先删除旧节点再按请求创建，新节点权限不继承旧节点；其他命名空间的替换返回路径已存在。
9. SubmitBatch 先整体校验请求号、路径、主次号与种类，任一非法整组返回 ErrInvalidRequest 且不产生任何裁决；超过单次提交上限返回 ErrBatchTooLarge；合法请求逐条裁决。
10. 白名单收紧只影响之后的裁决，已经建立的节点不会因此自动删除。
11. 快照保留命名空间树、白名单代际、设备节点、已记录裁决与审计；恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变；审计按发生顺序编号，时间取自模块时钟，统计返回命名空间个数、节点个数、请求数与允许拒绝计数。

硬约束：白名单代际切换与请求裁决必须在同一临界区完成，同一组请求必须看到同一代际，已记录请求仍返回原结论（并发/原子）；同一请求号重复提交返回原结论与序号，不产生新节点或新计数（幂等/顺序）；每命名空间的节点个数与每组请求数由配置封顶，非正上限表示不限制（上限/预算）；节点与审计按路径和发生顺序固定排序，同一输入在任何调用顺序下裁决一致（确定性/顺序）。

请交回字符与块设备共用主号时的裁决、嵌套命名空间越界请求的原因，以及一次快照往返后重复请求的序号。

## 运行方式

```bash
go test ./...
```
