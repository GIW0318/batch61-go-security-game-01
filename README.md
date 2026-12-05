# batch61-go-safety-vuln-02

模块路径：`gsb/batch61-go-safety-vuln-02`
包名：`task`
实现文件：`proto_pollution_auditor.go`
用例目录：`tests/`

## 题面

对象合并路径的污染攻击审计出现了漏判：路径第一段是普通键、第二段才命中原型键时仍被判为安全；净化器只登记了单层键，却覆盖了更深的同名键；数组下标写法与数字字符串写法被当成不同路径，同一份输入得到两个结论。策略代际推进后，旧结论还能被查回并继续作为放行依据；同一路径在净化器增删前后得到的结论没有记录代际，无法判断是否仍然适用；请求也没有区分源与汇点，跨组合的覆盖被错误复用。需要在模块 `gsb/batch61-go-safety-vuln-02` 的文件 `proto_pollution_auditor.go` 中实现包名 `task`、核心类型 `ProtoPollutionAuditor` 的合并审计：路径规范化、原型键识别、净化覆盖、策略代际与结论留存。

公开接口：NewProtoPollutionAuditor(cfg AuditConfig) *ProtoPollutionAuditor；Config() AuditConfig；RegisterSanitizer(s Sanitizer) error；RemoveSanitizer(id string) error；AdvancePolicy() int；Normalize(path string) ([]string, error)；Audit(req MergeRequest) (AuditResult, error)；Result(requestID string) (AuditResult, bool)；Generation() int；Stats() AuditStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 路径按点号与方括号切分为段序列，方括号下标与同值数字段视为同一段；空路径、空段或只有分隔符返回 ErrInvalidRequest。
2. 原型键为 __proto__、constructor、prototype，匹配忽略大小写。
3. 净化器标识必须唯一，源、汇点与键列表非空，覆盖深度必须为正，否则返回 ErrInvalidRequest；重复标识返回 ErrSanitizerExists。
4. 净化器只对登记的源与汇点组合生效，其他组合不享受覆盖；移除不存在的净化器返回 ErrSanitizerUnknown。
5. 合并请求号、源与汇点必须非空，键路径至少一条，否则返回 ErrInvalidRequest。
6. 单条路径段数超过 MaxPathDepth，或键路径条数超过 MaxKeysPerRequest，返回 ErrLimitExceeded，整个请求不求值；非正上限表示不限制。
7. 路径中任一段命中原型键，且该段位置超过所有匹配净化器的覆盖深度时，判定为污染；结论带规范化后的路径，原因为 proto pollution，不允许放行。
8. 净化器深度为 1 时只覆盖第一段原型键，第二段及更深仍需其他净化器覆盖。
9. 源与汇点相同但净化器登记的键不完全匹配时仍判污染；键匹配按段边界进行，不做子串匹配。
10. 同一请求号重复提交且内容相同，返回首次结论且不重复计数；内容不同返回 ErrRequestConflict。
11. 代际初始为 0；净化器增删与策略推进都会原子推进代际；Result 只返回当前代际的结论，旧代际结论不再有效。
12. 快照保留净化器、代际、请求结论与统计；恢复后旧代际结论仍无效，代际从恢复值继续递增；Restore 不接受空载荷或畸形载荷，返回 ErrBadSnapshot 且现有状态不变；Stats 返回请求数、通过数、拒绝数、净化器数与当前代际。

硬约束：同一请求必须看到完整的净化器集合，不能出现部分覆盖（并发/原子）；同一路径与同一净化器集合必须得到相同段序列与相同结论（确定性）；路径深度、键数与净化器数量都要封顶，超限失败关闭（上限/预算）。

请交回第二段原型键的判定结果、数组下标与数字段归一后的路径，以及策略代际推进前后的结论查询结果。

## 运行方式

```bash
go test ./...
```
