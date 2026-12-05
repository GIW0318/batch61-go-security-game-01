# batch61-go-safety-vuln-03

模块路径：`gsb/batch61-go-safety-vuln-03`
包名：`task`
实现文件：`mass_assignment_binder.go`
用例目录：`tests/`

## 题面

按角色权限绑定请求字段时出现了越权写入：父属性在白名单内，子属性没有登记却被一起写入；特权属性被显式提交后也进入了绑定结果；同一请求号在计划替换后被重新绑定，得到与首次不同的字段集合。另有字段名大小写不同、空字符串值与字段缺省混在一起，审计记录无法区分哪些字段真正被接受。需要在模块 `gsb/batch61-go-safety-vuln-03` 的文件 `mass_assignment_binder.go` 中实现包名 `task`、核心类型 `MassAssignmentBinder` 的字段绑定：角色、计划、属性路径、逐字段裁决与请求号幂等。

公开接口：NewMassAssignmentBinder(cfg BindConfig) *MassAssignmentBinder；Config() BindConfig；DefinePlan(plan BindPlan) (int, error)；RemovePlan(role, operation string) error；AssignRole(principal, role string) error；Plan(role, operation string) (BindPlan, bool)；Bind(req BindRequest) (BindResult, error)；Result(requestID string) (BindResult, bool)；Generation() int；Stats() BindStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 计划按角色与操作确定；角色或操作为空、路径含空段、同一计划内重复路径、可写与特权路径重叠，均返回 ErrInvalidRequest。
2. 同一角色与操作重复登记计划按整体替换处理，代际递增；代际初始为 0，首次登记计划后为 1；旧代际已产出的绑定结论仍按请求号保留，但不作为新请求的绑定依据。
3. 每个主体只有一个当前角色，主体或角色为空返回 ErrInvalidRequest；重新指派只影响之后的绑定。
4. 绑定请求号、主体与操作必须非空，字段集合不能为空，否则返回 ErrInvalidRequest；主体未指派角色返回 ErrPrincipalUnknown。
5. 角色与操作没有计划时返回 ErrPlanMissing；字段数超过 MaxFields 返回 ErrLimitExceeded，整个请求不绑定、不留结论。
6. 字段路径必须逐段精确匹配可写路径，父路径可写不代表子路径可写；未登记字段逐字段拒绝，拒绝原因记为 not writable，其余字段仍正常绑定。
7. 特权字段即使显式提交也不进入绑定，拒绝原因记为 privileged，对象属性保持不变。
8. 字段路径深度超过 MaxDepth 时只拒绝该字段，拒绝原因记为 too deep，并继续处理其他字段；空字符串是已提交的值，与字段缺省不同。
9. 字段名匹配区分大小写，同名但大小写不同的字段按未登记处理。
10. 同一请求号重复提交且主体、操作与字段完全一致时返回首次结论且不重复计数；内容不同返回 ErrRequestConflict。
11. 计划替换与绑定必须原子：一次绑定要么完整使用旧计划，要么完整使用新计划，不得出现一部分路径来自旧计划、另一部分来自新计划。
12. 快照保留计划、主体角色、代际与请求结论；恢复后计划与角色仍生效，恢复出的结论仍可按请求号查回；Restore 不接受空载荷或畸形载荷，返回 ErrBadSnapshot 且现有状态不变；Stats 返回计划数、主体数、请求数、绑定字段数与拒绝字段数。

硬约束：计划替换与绑定必须线性化，单次绑定只使用一个完整计划（并发/原子）；同一请求号的重复提交必须返回同一结论，不得二次写入（幂等/顺序）；字段数与路径深度都要封顶，超限按规则拒绝（上限/预算）。

请交回父路径与子路径的绑定差异、特权字段提交后的拒绝记录，以及同一请求号重复提交的字段集合。

## 运行方式

```bash
go test ./...
```
