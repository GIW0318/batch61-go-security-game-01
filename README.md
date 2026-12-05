# batch61-go-safety-vuln-01

模块路径：`gsb/batch61-go-safety-vuln-01`
包名：`task`
实现文件：`deserialization_gadget_gate.go`
用例目录：`tests/`

## 题面

反序列化漏洞入口的类图在扩充后出现了绕过：入口类本身在白名单内，但它调用的中间类没有登记，路径仍然落到执行汇点并被放行；某个白名单类的父类实现了危险接口，结论也没有拦住；搜索遇到环状引用时求值结果在两次调用之间还不一致。审计记录只留下通过或拒绝，没有留下命中的类路径，无法判断到底是哪一段链路绕过了白名单。需要在模块 `gsb/batch61-go-safety-vuln-01` 的文件 `deserialization_gadget_gate.go` 中实现包名 `task`、核心类型 `DeserializationGadgetGate` 的入口裁决：类图、白名单代际、有界可达搜索与路径结论。

公开接口：NewDeserializationGadgetGate(cfg GateConfig) *DeserializationGadgetGate；Config() GateConfig；RegisterClass(node ClassNode) error；RemoveClass(name string) error；SetWhitelist(classes []string) int；WhitelistGeneration() int；Evaluate(entry string) (Verdict, error)；Class(name string) (ClassNode, bool)；Stats() GateStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 类名必须非空且不能重复登记，重复返回 ErrClassExists；父类或调用列表中出现空项或重复项返回 ErrInvalidRequest。
2. 父类与调用关系允许后登记；求值时引用到未登记的类按拒绝处理，结论原因为 unknown class，不得返回通过。
3. 白名单每次整体替换，初始代际为 0，每次替换加一；空项返回 ErrInvalidRequest，重复项去重；SetWhitelist 返回新代际。
4. 入口类为空返回 ErrInvalidRequest，未登记返回 ErrClassUnknown；入口类不在当前白名单时直接拒绝，路径只含入口类。
5. 从入口类沿调用关系与父类关系做按层搜索，到达标记为危险汇点的类即为命中，路径按入口到汇点排列。
6. 到达危险汇点的最短路径只要含有未列入白名单的类，就拒绝整条请求并给出该路径；只有路径全部在白名单内才通过。
7. 父类实现危险接口时，子类即使在白名单内，只要该父类不在白名单，按上一条拒绝。
8. 多条路径到达汇点时返回最短路径；长度相同时按类名字典序取最小，保证同一类图与同一白名单得到相同路径与结论。
9. 搜索受 MaxDepth 与 MaxNodes 约束，两者非正时默认上限分别为 16 与 256；预算耗尽时保守拒绝并返回 ErrBudgetExhausted，绝不返回通过结论；同一类在路径中重复出现时只展开一次，不得因此改变结论。
10. 删除类后，指向它的引用按未登记处理；删除不存在的类返回 ErrClassUnknown；类图、白名单与代际变更后统计同步更新。
11. 快照保留类图、白名单与代际；恢复后求值必须使用恢复出的白名单，旧代际不参与判断。
12. Restore 不接受空载荷或畸形载荷，返回 ErrBadSnapshot 且现有状态不变；Stats 返回类数、产生结论的求值次数、通过与拒绝数、当前代际。

硬约束：同一请求在白名单切换时必须整体看到旧代际或新代际，不能混用两份名单（并发/原子）；同一类图与白名单必须产生相同结论和相同路径（确定性）；搜索深度与访问节点数都必须封顶，超限失败关闭（上限/预算）。

请交回未登记中间类的命中路径、父类危险接口的裁决结果，以及预算耗尽时的结论类型。

## 运行方式

```bash
go test ./...
```
