# batch61-go-safety-auth-08

模块路径：`gsb/batch61-go-safety-auth-08`
包名：`task`
实现文件：`unsolicited_assertion_gate.go`
用例目录：`tests/`

## 题面

身份提供方直接发起的断言在没有本地请求关联的情况下被放进受理点：签名校验已经通过，但该身份提供方在本地并没有被显式允许；同一个断言标识在新鲜窗口内被重复提交时又会再次放行；目标地址只差一个默认端口就被判成不同目标。范围是模块 gsb/batch61-go-safety-auth-08 的 unsolicited_assertion_gate.go，包名 task，核心类型 UnsolicitedAssertionGate，负责为没有请求关联的断言维护按身份提供方的准入策略、受众登记与断言标识重放记录。

公开接口：NewUnsolicitedAssertionGate(cfg GateConfig) (*UnsolicitedAssertionGate, error)；Config() GateConfig；SetNow(now time.Time)；SetPolicy(identityProvider string, policy AdmissionPolicy) error；RemovePolicy(identityProvider string) error；RegisterAudience(audience string) error；Admit(assertion UnsolicitedAssertion) (AdmissionDecision, error)；IsSeen(assertionID string) bool；Stats() GateStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 构造要求重放记录上限为正；不满足返回 ErrInvalidRequest。
2. 准入策略按身份提供方登记：标识非空；启用策略必须给出至少一个允许目标和正的新鲜窗口，新鲜窗口从断言签发时刻算起；移除未登记策略返回 ErrPolicyNotFound。
3. 未登记策略的身份提供方一律拒绝，理由 unknown_identity_provider；策略存在但启用标记为假时即使签名校验通过也拒绝，理由 policy_disabled。
4. 签名校验结论为假时拒绝，理由 signature_invalid；签名结论为真的断言仍要按策略、目标、受众、新鲜度、有效期和重放逐项核对。
5. 收件目标必须与策略中的某个允许目标等价；等价按归一后的形式比较，同一主机带默认端口与不带默认端口视为同一目标，路径与查询串必须一致；不匹配或缺失时拒绝，理由 target_mismatch。
6. 受众必须已经登记；未登记、缺失或与登记值不逐字相等时拒绝，理由 audience_mismatch；登记接口要求受众非空，重复登记视为成功。
7. 断言签发时刻不得晚于当前时刻，且与当前时刻的距离不得超过策略的新鲜窗口；违反时拒绝，理由 stale_assertion。
8. 断言带有明确失效时刻时，当前时刻不得达到该时刻；否则拒绝，理由 expired_assertion；失效时刻为零表示不额外设限。
9. 断言标识在新鲜窗口内只能放行一次；同一标识再次到达时拒绝，理由 replay_detected，且不改变已有记录的接受时刻；查询接口只在记录仍处于窗口内时报告为已见。
10. 重放记录数量达到上限且窗口内没有可清理记录时，拒绝新断言，理由 replay_record_full；不得淘汰仍在窗口内的记录来腾出位置。
11. 统计需要给出策略数、受众数、放行数、拒绝数、当前重放记录数与上限。
12. 快照必须保留策略（含允许目标、新鲜窗口、启用标记）、受众、重放记录及其接受时刻与窗口、重放上限；Restore 拒绝空载荷或损坏载荷，返回 ErrBadSnapshot，且现有策略与记录不变。

硬约束：同一断言标识的并发准入只能成功一次（并发/原子）；窗口内的重放记录不得因记录清理而重新可用（上限/预算）；策略与受众变更必须与准入判定互斥（并发/原子）；快照往返后重放保护仍然有效（快照/恢复）。

请交回同一断言标识连续准入的结果、策略关闭与签名通过组合下的结论，以及重放记录达到上限前后的放行计数。

## 运行方式

```bash
go test ./...
```
