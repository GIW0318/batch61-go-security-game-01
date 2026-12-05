# batch61-go-safety-vuln-06

模块路径：`gsb/batch61-go-safety-vuln-06`
包名：`task`
实现文件：`cluster_role_escalation_graph.go`
用例目录：`tests/`

## 题面

集群角色调整后，授权图给出了互相矛盾的提权结论：同一主体先被判为安全，角色规则修改后缓存仍返回旧结论；带聚合标记的角色只拿到直接绑定的规则，聚合进来的规则没有进入并集；绑定到组的成员始终看不到组上的角色。角色修订推进后，旧结论没有整体失效，通配动词与子资源组合也没有被识别成提权边。

模块 gsb/batch61-go-safety-vuln-06 的文件 cluster_role_escalation_graph.go 需要实现包名 task、核心类型 ClusterRoleEscalationGraph，负责角色状态迁移、规则与聚合标记、主体与组绑定、提权路径搜索、权限聚合审计、结论缓存以及状态快照。

公开接口：NewClusterRoleEscalationGraph(cfg GraphConfig) *ClusterRoleEscalationGraph；Config() GraphConfig；CreateRole(roleID string) error；ActivateRole(roleID string) error；RetireRole(roleID string) error；LabelRole(roleID string, labels []string) error；SetAggregation(roleID string, labels []string) error；AddRule(roleID string, rule Rule) error；Bind(subjectID, roleID string) error；Unbind(subjectID, roleID string) error；AddGroupMember(groupID, subjectID string) error；RemoveGroupMember(groupID, subjectID string) error；ReviseRole(roleID string) (int, error)；Evaluate(subjectID string) (Verdict, error)；EffectiveRules(subjectID string) ([]Rule, error)；LookupRole(roleID string) (Role, bool)；Stats() GraphStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. 角色标识为空返回 ErrInvalidRequest；重复创建返回 ErrRoleExists；新角色处于草案状态、修订号为一；未知角色返回 ErrRoleNotFound。
2. 草案可生效，生效角色可退役；对非草案生效返回 ErrRoleNotDraft，对非生效角色退役返回 ErrRoleNotActive，对已退役角色再次生效或退役返回 ErrRoleRetired；退役角色的绑定不再参与求值。
3. 规则必须同时给出非空动词与非空资源，否则返回 ErrRuleInvalid；规则追加到生效或草案角色都允许，并推进角色修订号。
4. 只有生效角色可以被绑定；空白主体返回 ErrInvalidRequest；重复绑定同一主体与角色视为成功；撤销不存在的绑定返回 ErrBindingNotFound。
5. 组以 group: 前缀标识，组成员可以是一个主体，也可以是另一个组；组成员关系只影响绑定到该组的规则，不改变直接绑定。
6. 提权边由动词与资源共同判定：动词包含 bind、escalate、impersonate 或通配符，且资源为通配资源、角色治理资源或带子资源通配的资源时成立；普通读动词即使资源为通配也不成立。
7. 聚合标记中的每一项都必须与候选生效角色的标记匹配，候选角色才被聚合；聚合角色的规则并入引用它的角色，退役角色不参与聚合；被聚合角色自身的聚合规则继续传递。
8. 同一主体可达的全部提权路径按角色序列排序，先按路径长度、再按角色标识逐位比较；结果不得超过配置的路径条数，超出时截断并标记截断位。
9. 图遍历访问的角色数超过配置上限返回 ErrGraphBudget，且不返回部分结论；非正上限表示不限制。
10. 任一角色修订、绑定、聚合标记或组成员变化都推进图修订并使全部主体结论缓存失效；同一图修订下重复求值命中缓存。
11. 有效规则返回主体经直接绑定、组绑定与聚合可达的规则并集，按先直接角色、再聚合角色的稳定顺序去重；统计返回角色数、生效角色数、绑定数、组成员数、求值数、提权数与缓存命中数。
12. 快照保留角色状态与修订、规则、标记、聚合标记、全部绑定与组成员、图修订与计数；恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变。

硬约束：角色修订推进与缓存失效必须原子完成，求值不得读到一半旧一半新的规则（并发/原子）；角色修订、绑定、组成员与图修订必须随快照往返（快照/恢复）；遍历角色数与返回路径条数封顶，超限失败关闭或截断并标记（上限/预算）；同一图修订下路径顺序与结论必须确定（确定性/顺序）。

请交回聚合角色并入后的提权路径、修订推进前后的缓存结论，以及路径条数触顶时的截断标记。

## 运行方式

```bash
go test ./...
```
