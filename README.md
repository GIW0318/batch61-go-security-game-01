# batch61-go-safety-vuln-05

模块路径：`gsb/batch61-go-safety-vuln-05`
包名：`task`
实现文件：`ssti_expression_guard.go`
用例目录：`tests/`

## 题面

模板渲染接入后，表达式求值开始越界：已经被策略拒绝的成员访问在索引写法下仍能取到值；函数白名单收紧后，处理中的渲染一部分用旧集合一部分用新集合；模板里一层层拼接的成员路径没有节点上限，单个模板可以让求值器遍历很深的链。策略本身按代际替换，但拒绝结论没有带出具体节点，排查时无法定位是哪一段表达式越界。

模块 gsb/batch61-go-safety-vuln-05 的文件 ssti_expression_guard.go 需要实现包名 task、核心类型 SstiExpressionGuard，负责模板编译、节点与深度预算、策略代际、表达式沙箱求值、拒绝路径记录以及状态快照。

公开接口：NewSstiExpressionGuard(cfg GuardConfig) *SstiExpressionGuard；Config() GuardConfig；SetPolicy(policy EvalPolicy) int；CurrentPolicy() EvalPolicy；CompileTemplate(templateID, source string) (TemplateInfo, error)；LookupTemplate(templateID string) (TemplateInfo, bool)；RemoveTemplate(templateID string) error；Render(templateID string, values map[string]string) (RenderResult, error)；Rejections() []Rejection；Stats() GuardStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. 模板标识或源文本为空返回 ErrInvalidRequest；重复标识返回 ErrTemplateExists；未知模板在查询、渲染与移除时分别返回 ErrTemplateNotFound。
2. 模板以普通文本和双花括号表达式组成；表达式支持成员路径、管道过滤器与函数调用；括号不配对、表达式为空或参数残缺返回 ErrBadTemplate。
3. 编译时统计表达式节点个数，成员路径的每一段、每个过滤器与每个函数调用各计一个节点；节点总个数超过配置上限返回 ErrNodeBudget 且不保存模板；成员路径层数与函数参数嵌套深度超过上限返回 ErrDepthBudget。
4. 过滤器只接受策略白名单中的名称；名称不在白名单返回 ErrFilterDenied；名称在白名单但求值器不支持返回 ErrUnknownFilter。
5. 函数只接受策略白名单中的名称；名称不在白名单返回 ErrFunctionDenied；参数个数不符返回 ErrBadCall；函数结果按字符串返回。
6. 成员路径的每一段都要与策略的禁止成员集合比较；任一段命中返回 ErrDeniedMember，并记录模板标识与节点路径；索引写法与点号写法使用同一套成员判定。
7. 渲染所需变量不在取值表中返回 ErrUnknownVariable；首个越界节点即终止整条模板，不得输出部分结果。
8. 拒绝记录的节点路径由表达式序号与段序号组成，同一模板同一输入必须得到同一路径；拒绝记录按发生顺序追加。
9. 策略设置把代际加一并返回新代际；代际从一开始，后续渲染结果必须带出本次使用的代际。
10. 渲染开始时固定策略快照；渲染过程中发生的策略替换不得影响本次求值，后续渲染才使用新代际。
11. 过滤器链按从左到右顺序应用；链中任一步类型不匹配返回 ErrTypeMismatch；最后一个过滤器的结果类型决定输出形态。
12. 快照保留模板源文本、节点统计、策略代际、白名单、禁止成员、拒绝记录与计数；恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变。统计返回模板数、当前策略代际、渲染完成数、渲染拒绝数与编译拒绝数。

硬约束：策略代际切换与渲染取快照必须原子完成，处理中的渲染只能看到开始时的策略（并发/原子）；模板节点统计、策略与拒绝记录必须随快照往返（快照/恢复）；节点总数与表达式深度封顶，超限失败关闭（上限/预算）；同一模板同一取值表的输出与拒绝路径必须确定（确定性）。

请交回被禁止成员在点号与索引两种写法下的节点路径、策略替换前后同一模板的渲染结论，以及节点预算耗尽时的拒绝计数。

## 运行方式

```bash
go test ./...
```
