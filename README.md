# batch61-go-safety-vuln-10

模块路径：`gsb/batch61-go-safety-vuln-10`
包名：`task`
实现文件：`xxe_entity_gate.go`
用例目录：`tests/`

## 题面

文档解析服务在处理带实体声明的报文时出现展开失控：内部实体互相引用后解析线程长时间不返回，参数实体在正文中被当成普通文本继续展开，外部实体的地址只校验了声明里的一段就放行；被拒绝的文档还留下了部分展开内容，后续请求能看到半棵树。同一文档反复提交又会重复消耗展开预算，使正常文档在预算耗尽后被误拒。模块 gsb/batch61-go-safety-vuln-10 的文件 xxe_entity_gate.go 需要实现包名 task、核心类型 XxeEntityGate，负责实体图收集、外部实体许可、展开预算、文档解析与拒绝回退。

公开接口：NewXxeEntityGate(cfg XxeConfig) *XxeEntityGate；Config() XxeConfig；AddAllowedScheme(scheme string) error；AddAllowedHost(host string) error；ParseEntities(payload []byte) (EntityGraph, error)；Entity(name string) (EntityDecl, bool)；Evaluate(req XxeRequest) (Document, error)；Lookup(docID string) (Document, bool)；Stats() XxeStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 文档标识与载荷都不能为空；载荷字节数超过 MaxDocumentBytes 返回 ErrDocumentTooLarge；声明数量超过 MaxEntities 返回 ErrEntityLimit；各项上限非正表示不限制。
2. ParseEntities 只收集文档类型声明中的实体，按声明顺序返回；支持内部实体、SYSTEM 外部实体与参数实体；声明语法不完整或缺少内部子集结束标记返回 ErrMalformedEntity；Entity 返回最近一次收集到的同名声明。
3. 外部实体先按声明中的协议与主机做许可判断，协议与主机必须都在许可集合内，许可集合登记与比较都统一小写，重复登记视为成功；不许可返回 ErrExternalDenied；许可通过但请求没有给出该实体的解析结果时返回 ErrExternalUnresolved。
4. 外部实体还要接受最终地址的协议与主机复核，声明地址与最终地址不一致时按最终地址重新裁决；重定向的每一跳都必须落在许可集合内。
5. 内部实体按声明顺序展开，实体值内可以引用其他内部实体；展开深度从一层开始计算，超过 MaxEntityDepth 返回 ErrDepthBudget。
6. 展开总字节以展开后的正文长度计，超过 MaxExpandedBytes 返回 ErrExpandedBudget；外部实体内容按字面插入，不再展开其中的引用。
7. 实体图出现直接或间接环时返回 ErrEntityCycle；成环判定优先于深度与字节判定，拒绝时不得消耗剩余预算。
8. 正文中引用参数实体返回 ErrParameterReference；引用未声明实体返回 ErrUnknownEntity；参数实体只在内部子集中参与声明收集；同名参数实体重复声明按首次生效，零字节实体按空值处理。
9. 同一文档标识与同一载荷重复提交返回首次结果，不重复消耗预算；同一标识换载荷返回 ErrDocConflict。
10. 解析成功后文档按标识保存，正文、实体数、展开字节与最大深度随文档返回；Lookup 只返回已完成的文档。
11. 任一拒绝都不得留下部分文档或部分预算，拒绝计数增加；成功文档累计展开字节、峰值深度与外部解析结果计数。
12. 快照保留许可集合、最近实体图、文档与计数；恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变。

硬约束：拒绝与文档保存必须同一步完成，拒绝后不留下部分文档树，也不改变已完成文档（并发/原子）；同一标识与同一载荷重复提交得到同一结果、同一预算消耗（幂等/顺序）；展开深度、展开字节、声明数量与文档字节都必须封顶并失败关闭（上限/预算）；实体必须按声明顺序展开，同一输入在任何调用顺序下得到相同正文与相同深度（确定性）。

请交回内部实体成环、外部地址未获许可与展开字节超限三种输入下的拒绝结论，以及拒绝前后的预算计数。

## 运行方式

```bash
go test ./...
```
