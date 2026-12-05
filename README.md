# batch61-go-safety-sys-05

模块路径：`gsb/batch61-go-safety-sys-05`
包名：`task`
实现文件：`xattr_namespace_warden.go`
用例目录：`tests/`

## 题面

一个普通用户在符号链接上写入受信命名空间属性后，安全模块读到了不该存在的数据；同一索引节点的一组属性替换只有一半生效；一个键从长值改成短值时被总字节预算错误拒绝，审计记录里也看不出哪次替换只完成了一半。命名空间准入、权限裁决与多键提交没有落在同一套状态里，需要在模块 gsb/batch61-go-safety-sys-05 的文件 xattr_namespace_warden.go 中实现包名 task、核心类型 XattrNamespaceWarden 的扩展属性管理。

公开接口：NewXattrNamespaceWarden(cfg XattrConfig) *XattrNamespaceWarden；Config() XattrConfig；SetNow(now time.Time)；CreateNode(path string, kind NodeKind) error；SetXattr(path, name string, value []byte, actor Actor) error；SetXattrs(path string, updates []XattrUpdate, actor Actor) error；GetXattr(path, name string) ([]byte, bool)；ListXattrs(path string) []XattrEntry；RemoveXattr(path, name string, actor Actor) error；UserBytes(path string) (int, bool)；Stats() XattrStats；AuditLog() []XattrEvent；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. CreateNode 要求路径非空且不重复，节点类型只能是普通文件、目录或符号链接；重复返回 ErrExists，类型非法返回 ErrInvalidRequest；节点类型决定后续可写的命名空间。
2. 属性名必须带 user、trusted、security 之一作为前缀且前缀后非空，否则 Set、Remove 与组替换都返回 ErrBadNamespace。
3. user 命名空间只允许普通文件与目录，任何调用方都可写；符号链接上的 user 属性返回 ErrNodeKindDenied，既不写入也不计入预算。
4. trusted 命名空间要求调用方带提升权限，且只允许普通文件与目录；符号链接上的 trusted 写入一律拒绝，低权限返回 ErrPermissionDenied。
5. security 命名空间要求提升权限，普通文件、目录与符号链接都可写。
6. 单值长度超过 MaxValueSize 返回 ErrValueTooLarge；user 命名空间的每节点总字节超过 MaxUserBytes 返回 ErrBudgetExceeded，失败时不得留下新值，也不改变已有值、预算计数与审计记录。
7. 替换同名键时按旧值扣除、新值计入后的净增量核对预算；预算只统计 user 命名空间。
8. 零长度值是已存在的有效值，与删除操作不同；只有 RemoveXattr 或组内删除标记才会移除键。
9. RemoveXattr 与 SetXattr 使用同一套命名空间、权限与节点类型裁决；键不存在返回 ErrAttrNotFound，节点不存在返回 ErrNotExists。
10. SetXattrs 要求更新列表非空且键不重复；先对全部更新做校验并计算最终总字节，任一失败整组不落地；成功后按提交顺序逐个记录审计。
11. 快照保留节点类型、全部属性值与审计；恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变；恢复后的属性仍按同一套命名空间规则参与后续写入与删除；列表按属性名排序，审计时间取自模块时钟，统计返回节点个数、属性数与 user 字节数。

硬约束：同一节点的多键替换必须整组提交，任一键校验失败都不得留下部分写入，旧值在失败后可继续读取（并发/原子）；节点类型、全部属性值与审计必须随快照完整往返，恢复失败不得破坏现有状态（快照/恢复）；单值与 user 命名空间总字节由配置封顶，非正上限表示不限制，替换按净增量核对（上限/预算）；属性列表固定按名字排序，审计序号单调递增（确定性/顺序）。

请交回符号链接上各命名空间的写入结论、一次多键替换失败后的旧值，以及按净增量计算后的 user 字节数。

## 运行方式

```bash
go test ./...
```
