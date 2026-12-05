# batch61-go-safety-auth-06

模块路径：`gsb/batch61-go-safety-auth-06`
包名：`task`
实现文件：`kerberos_transited_policy.go`
用例目录：`tests/`

## 题面

跨域认证的请求在受理域一侧被反复放行，事后核对却发现凭据的转域序列里出现了从未登记过的中间域；另一些请求的转域路径本身全部可信，却因为路径过长被当成正常直达处理。更麻烦的是，本地收紧可信域之后，先前已经判定通过的请求仍然凭借旧结论继续通过。范围是模块 gsb/batch61-go-safety-auth-06 的 kerberos_transited_policy.go，包名 task，核心类型 KerberosTransitedPolicy，负责维护本地信任配置（可信域集合、别名等价组、最大转域深度），并对跨域凭据的转域序列逐跳核验后给出可复核的判定。

公开接口：NewKerberosTransitedPolicy(cfg TransitConfig) (*KerberosTransitedPolicy, error)；Config() TransitConfig；AddTrustedRealm(realm string) error；RemoveTrustedRealm(realm string) error；AddRealmAlias(alias, canonical string) error；SetMaxDepth(depth int) error；Version() int；Evaluate(req TransitRequest) (TransitDecision, error)；Confirm(decision TransitDecision) error；Snapshot() ([]byte, error)；Restore(data []byte) error；Stats() TransitStats。

需要落地的行为：
1. 构造要求本地受理域非空、最大深度至少为 1；不满足返回 ErrInvalidRequest。初始配置版本为 1。
2. 可信域增删：空域名返回 ErrInvalidRequest；重复加入视为成功；删除未登记域返回 ErrRealmNotTrusted；任何实际变更都推进配置版本。
3. 别名登记：别名与基准名都不得为空且不得相同；同一别名重复登记为成功；同一别名指向不同基准名返回 ErrAliasConflict；等价关系按组传递。
4. 同域直达：签发域与受理域属于同一等价组且转域序列为空时放行，深度为 0，判定理由为 allowed。
5. 跨域凭据必须携带转域序列，序列从签发域开始、到本地受理域之前结束；跨域凭据的空序列一律拒绝，理由 empty_transited_path；任一位置为空字符串返回 ErrInvalidRequest；受理域不属于本地等价组时拒绝，理由 foreign_service_realm。
6. 转域序列中的每一跳都必须在可信域集合内；判定时先把域名按别名等价组归一，再比较归属；出现不可信跳时拒绝，理由 untrusted_transited_realm。
7. 转域深度按归一后不同域的个数计算；深度超过当前最大深度时即使每一跳都可信也拒绝，理由 transit_depth_exceeded。
8. 同域凭据携带非空转域序列属于自相矛盾，拒绝，理由 invalid_ticket。
9. Evaluate 返回的判定携带生成时的配置版本、归一后的路径、深度与理由；版本用于复核。
10. Confirm 只接受当前配置版本且结论为放行的判定；版本不一致返回 ErrStaleDecision，结论为拒绝返回 ErrDecisionRejected。
11. 统计给出可信域数、别名等价组数、评估次数、放行次数、拒绝次数与配置版本；快照必须保留本地域、最大深度、可信域、别名对、配置版本与统计计数；恢复后版本从快照值继续，不能回到 1，旧判定按版本复核仍然失效。
12. Restore 拒绝空载荷与无法识别的载荷，返回 ErrBadSnapshot，且原配置与计数保持不变。

硬约束：判定与配置版本绑定，任何配置变更后旧判定不得复用（版本/顺序）；域名归一步骤保证同一等价组在任何登记顺序下得到相同归属（确定性）；可信域与别名的并发增删和判定必须互斥（并发/原子）；快照往返后版本、路径结论与计数必须一致（快照/恢复）。

请交回同一份跨域凭据在别名归一前后的逐跳结论、深度超限时的拒绝理由，以及配置版本推进后旧判定的复核结果。

## 运行方式

```bash
go test ./...
```
