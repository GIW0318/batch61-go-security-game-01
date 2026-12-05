# batch61-go-safety-sys-09

模块路径：`gsb/batch61-go-safety-sys-09`
包名：`task`
实现文件：`binfmt_registration_guard.go`
用例目录：`tests/`

## 题面

二进制格式注册在匹配和替换上出现偏差：解释器路径位于可被普通用户改写的目录，注册仍然成功；同名注册被替换后，新旧两条记录同时参与匹配；解释器通过符号链接指向另一个位置时，写入检查看的是链接而不是最终目标。范围是 gsb/batch61-go-safety-sys-09 的 binfmt_registration_guard.go，核心类型 BinfmtRegistrationGuard，负责路径事实登记、格式注册准入策略、同名替换、禁用启用、按注册顺序匹配与审计。

公开接口：NewBinfmtRegistrationGuard(cfg BinfmtConfig) *BinfmtRegistrationGuard；Config() BinfmtConfig；SetNow(now time.Time)；SetPathFact(fact PathFact) error；Register(reg FormatRegistration) (RegistrationInfo, error)；Replace(name string, reg FormatRegistration) (RegistrationInfo, error)；Disable(name string) error；Enable(name string) error；Remove(name string) error；Match(magic []byte) (MatchResult, bool)；Inspect(name string) (RegistrationInfo, bool)；List() []RegistrationInfo；Stats() BinfmtStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 格式名称、魔数与掩码都不得为空；掩码长度必须与魔数一致，掩码不得全为零，否则返回 ErrInvalidRequest。
2. 解释器路径必须是规范绝对路径：以斜杠开头、经路径清理后与原值一致、无结尾斜杠、长度不超过配置上限；违反分别返回 ErrInvalidPath 或 ErrPathTooLong。
3. 路径事实按规范绝对路径登记，同一路径再次登记以最新事实为准，可标注是否可被非特权写入以及符号链接目标，符号链接目标也必须是规范绝对路径；未知路径视为无法确认，注册时返回 ErrInterpreterUnverified。
4. 解释器路径及其符号链接链上的每一跳都必须已登记且不可写；路径可写返回 ErrInterpreterWritable，符号链接成环返回 ErrSymlinkLoop，跳数超过配置上限返回 ErrSymlinkDepth。
5. 注册成功分配递增的注册顺序号，初始代际为一、状态为活动；Inspect 返回名称、顺序、代际、活动标记、解释器原路径与解析后路径；List 按注册顺序返回全部注册项。
6. 活动名称不可重复，重复注册返回 ErrNameExists；注册项总数受配置上限约束，超出返回 ErrRegistrationBudget 且不改变已有项。
7. 禁用项不再参与匹配，但继续占用名称与注册顺序；重复禁用视为成功，未知名称返回 ErrNameUnknown；启用只恢复活动标记，不改变顺序与代际。
8. 移除项释放名称和名额；移除未知名称返回 ErrNameUnknown；移除后同名可以重新注册，新项取得新的顺序号。
9. Match 按注册顺序取第一个活动命中项，结果带名称、解释器、顺序与代际：只有掩码中置位的比特参与比较，输入长度不足以覆盖掩码时跳过该项；全部不命中返回 false。
10. 同名替换先让旧项失效再激活新项，整个过程一步生效；新项沿用原注册顺序、代际加一，匹配结果不得同时出现新旧两条活动项。
11. 替换的解释器同样要通过规范路径、路径事实与可写检查；替换失败保留原项原样；替换成功写一条审计记录。
12. 快照保留注册项、活动标记、顺序号、代际、路径事实与审计记录；恢复后匹配顺序与代际继续，空载荷或不可识别载荷返回 ErrBadSnapshot 且现有状态不变；Stats 报告注册项数、活动数、禁用数、路径事实数与审计条数。

硬约束：同名替换必须原子完成，任何时刻不得出现两条同名的活动项（并发/原子）；同名同内容重复注册保持原结论（幂等/顺序）；注册项数量、路径长度与符号链接跳数都是硬上限（上限/预算）；匹配只由注册顺序、魔数、掩码与活动标记决定，同一输入结论固定（确定性）。

请交回一次同名替换前后的匹配结果、可写解释器被拒时的注册计数，以及禁用项前后的匹配差异；不得改动随附检查、跳过或按固定输入写死，只做本地实现且仅依赖标准库。

## 运行方式

```bash
go test ./...
```
