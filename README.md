# batch61-go-safety-vuln-09

模块路径：`gsb/batch61-go-safety-vuln-09`
包名：`task`
实现文件：`upload_polyglot_gate.go`
用例目录：`tests/`

## 题面

图片上传通道在类型校验与重编码之间出现判定分叉：声明为图片的文件只要魔数前缀对上就被直接放行，文件名后缀改写后仍能通过；带附加数据的图片被重编码后仍然入库，实际内容已不是声明的那种图片；隔离区里的条目过了存活期还能被继续检查。上传入口无法证明落库内容与声明一致。模块 gsb/batch61-go-safety-vuln-09 的文件 upload_polyglot_gate.go 需要实现包名 task、核心类型 UploadPolyglotGate，负责类型策略登记、内容摘要、隔离区管理、类型与魔数裁决、重编码一致性检查和按摘要落库。

公开接口：NewUploadPolyglotGate(cfg GateConfig) *UploadPolyglotGate；Config() GateConfig；SetNow(now time.Time)；PolicyGeneration() int；AddTypePolicy(p TypePolicy) (int, error)；Ingest(req UploadRequest) (UploadRecord, error)；Inspect(uploadID string) (UploadVerdict, error)；Lookup(digest string) (UploadVerdict, bool)；Record(uploadID string) (UploadRecord, bool)；ExpireQuarantine() int；Stats() UploadStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 上传标识、范围、文件名与声明类型都非空，内容不得为空；内容字节数超过 MaxBytes 返回 ErrTooLarge；未登记声明类型时检查结论为拒绝，不算调用错误。
2. 类型策略必须同时给出媒体类型、扩展名与非空魔数；策略代际从零开始；重复媒体类型优先返回 ErrPolicyExists；策略条数达到 MaxPolicies 返回 ErrPolicyLimit，非正不限制；每次成功登记推进一代，记录保留登记时的代际。
3. Ingest 计算摘要并把条目置为隔离状态；同一主体范围的隔离条数达到 MaxQuarantinePerScope 后返回 ErrQuarantineFull，不同主体范围各自计数，非正不限制。
4. 同一内容摘要重复提交返回首次记录，含首次标识、状态与存储位置，不新增隔离条目；同一上传标识被不同内容复用返回 ErrUploadIDConflict。
5. Inspect 按记录登记时的策略代际取策略；扩展名按小写比较，必须与策略扩展名一致，否则拒绝。
6. 内容前缀必须与策略魔数逐字节一致；不一致时直接拒绝，不再进入图片解码。
7. 图片策略要求内容能够完整解码；解码得到的像素总数超过 MaxPixels 时拒绝，MaxPixels 非正不判定；解码后再编码得到的像素摘要必须与首次解码一致，解码失败同样拒绝。
8. 解码结束标记之后仍有非空字节的，判为重编码残留并拒绝；结束标记之前的附加元数据不参与残留判定。
9. 多帧图片的任意帧与任意位置出现脚本片段、事件属性、脚本协议或嵌入框架时，不论声明类型一律转为下载，先于残留判定。
10. 通过时存储路径由内容摘要生成，为 objects/<摘要前两位>/<摘要>，不含原文件名；转下载时路径形式为 downloads/<摘要前两位>/<摘要>。
11. 隔离条目从创建时刻起超过 QuarantineTTL 即失效，清理操作返回移除条数；已裁决条目不受清理影响，过期条目不占隔离上限，非正不过期。
12. 结论产生即固定，重复检查返回同一结论；快照保留策略与代际、全部记录、摘要、结论、存储路径与计数，恢复不接受空载荷或坏载荷，返回 ErrBadSnapshot 且现有状态不变。

硬约束：检查通过后才把内容移出隔离区，并发提交同一摘要只能产生一个隔离条目和一个结论（并发/原子）；同一摘要与同一上传标识重复提交得到相同结论和相同存储位置，策略代际只影响登记在其后的记录（幂等/顺序）；内容字节、解码像素、隔离条数与策略条数都必须封顶并失败关闭（上限/预算）；同一内容、同一策略代际与同一检查顺序必须得到相同结论与相同路径（确定性）。

请交回同一类型在扩展名改写、附加残留与主动内容三种输入下的裁决，以及重复提交同一摘要的隔离条数与存储路径。

## 运行方式

```bash
go test ./...
```
