# batch61-go-game-dev-03

模块路径：`gsb/batch61-go-game-dev-03`
包名：`task`
实现文件：`material_substitute_planner.go`
用例目录：`tests/`

## 题面

制作一件道具时缺口材料沿替代链折算后，预留结果与需求单不符：三层替代链末端仍然缺料，规划却留下了一半预留；同一材料明明背包里够用，规划仍优先走了替代并把别的材料扣掉；需求下调后，原先多预留的材料未释放。玩家看到可制作却提交失败，背包数量也对不上。需要在模块 gsb/batch61-go-game-dev-03 的文件 material_substitute_planner.go 中实现包名 task、核心类型 MaterialSubstitutePlanner 的材料替代规划：材料余量登记、族系替代规则、按缺口递归折算、整单预留、提交、释放与快照恢复。

公开接口：NewMaterialSubstitutePlanner(cfg SubstituteConfig) *MaterialSubstitutePlanner；Config() SubstituteConfig；SetAvailable(materialID string, quantity int) error；Available(materialID string) (int, bool)；AddSubstitute(fromID, toID string, num, den int) error；Plan(requestID string, demands []MaterialDemand) (PlanResult, error)；Commit(requestID string) (PlanResult, error)；Release(requestID string) error；AdjustDemand(requestID string, demands []MaterialDemand) (PlanResult, error)；Inspect(requestID string) (PlanResult, bool)；Stats() PlannerStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：1) 材料余量登记时材料标识为空返回 ErrInvalidRequest，数量为负返回 ErrInvalidRequest；数量为零表示该材料无可用余量；重复登记覆盖为该数量。2) 替代规则要求两端材料标识非空、比例分子与分母都为正，否则返回 ErrInvalidRequest；同一 from 到同一 to 的规则重复返回 ErrRuleExists；同一 from 的多条规则按登记先后形成固定优先级。3) 规划时请求号为空、需求列表为空、任一需求数量不为正或同一材料重复出现，返回 ErrInvalidRequest 且不产生预留、不记录请求号。4) 规划先看直接余量：某材料可用余量足够覆盖需求时只生成直接满足行，不得再沿替代链折算；需求按请求顺序处理，规划行按材料标识稳定排序。5) 直接余量不足时先用掉余量，再按该材料第一条可完整满足的替代规则折算缺口；折算数量按缺口乘分子除以分母向上取整。6) 替代目标同样先看余量，不足时继续沿规则递归；递归深度超过 MaxDepth 或单张需求单的规划行数超过 MaxPlanBranches 时返回 ErrUnsatisfiable 或 ErrPlanBudget，且整单不留下预留。7) 替代链末端材料既无余量也无规则时返回 ErrUnsatisfiable；规则不可满足时按登记顺序试下一条，全部失败才算不可满足。8) 规划成功时一次性预留全部直接与替代材料，余量相应减少并生成规划行，行上记录材料标识、预留数量、是否直接满足与替代深度；同一请求号再次规划返回首次结果并把重放标记置为真，不重复预留。9) Commit 把预留转为已提交，可用余量保持已扣减；重复提交同一请求号返回首次结果且不再次扣减；对不存在或已释放的请求号返回 ErrPlanNotFound。10) Release 释放预留并把数量还给可用余量，已提交的请求号返回 ErrPlanCommitted；重复释放返回 ErrPlanNotFound；释放后相同请求号不得再次恢复旧预留。11) AdjustDemand 用新的需求列表替换旧预留：先检查新需求能否完整预留，能则释放旧预留写入新规划，不能则保持旧预留并返回对应错误；新需求为空或含非法数量返回 ErrInvalidRequest。12) Stats 统计材料种数、可用余量总数、预留行数、已提交规划数、已释放规划数、不可满足次数与请求号记录数；快照保留配置、余量、规则、规划与请求号状态；Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有内容不变。

硬约束：整单预留要么全部成功要么全部不留下，替代失败必须回滚已计算部分（原子性）；替代深度、规划行数都受上限约束，超限失败关闭（上限/预算）；同一材料的替代规则按登记顺序选取，规划行排序稳定（确定性/顺序）。请交回三层替代链末端缺料后的预留状态、可直接满足材料是否走了替代，以及同一请求号重复规划前后的可用余量。

## 运行方式

```bash
go test ./...
```
