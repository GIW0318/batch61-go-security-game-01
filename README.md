# batch61-go-safety-auth-07

模块路径：`gsb/batch61-go-safety-auth-07`
包名：`task`
实现文件：`subject_confirmation_arbiter.go`
用例目录：`tests/`

## 题面

同一条认证断言里同时带着持有者证明和承载者两种主体确认方式时，受理侧时而接受没有密钥材料的持有者证明，时而因为一条过期的候选把整条断言丢掉；收件人写错的断言还能落到默认消费点，而不认识的确认方法被当成承载者放行。范围是模块 gsb/batch61-go-safety-auth-07 的 subject_confirmation_arbiter.go，包名 task，核心类型 SubjectConfirmationArbiter，负责按固定强度裁决认证断言中的多个主体确认候选，核对收件人、各自有效时段与持有者密钥凭据。

公开接口：NewSubjectConfirmationArbiter(cfg ArbiterConfig) (*SubjectConfirmationArbiter, error)；Config() ArbiterConfig；SetNow(now time.Time)；Rank(method string) (int, bool)；RegisterKey(keyID string) error；RevokeKey(keyID string) error；Confirm(assertion Assertion) (ConfirmationDecision, error)；KnownMethods() []string；Stats() ArbiterStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 构造要求受理收件人非空；不满足返回 ErrInvalidRequest。
2. 确认方法强度固定为持有者证明高于发送方担保、发送方担保高于承载者；不认识的确认方法不参与裁决，KnownMethods 按强度从高到低返回三种已知方法，Rank 对已知方法返回固定强度，未知方法返回零与 false。
3. 断言标识、签发方、主体标识必须非空，候选列表不得为空；否则返回 ErrInvalidRequest。
4. 断言中出现持有者证明候选时，其密钥标识必须非空且已登记；缺密钥标识返回 ErrDowngradeRisk，密钥未登记返回 ErrKeyNotRegistered，整个断言不得改选较弱候选。
5. 每个候选的收件人必须与本地受理收件人逐字相等；不相等、缺失或带多余路径都不满足。
6. 每个候选的有效时段独立计算，左闭右开；起止时刻为零表示该侧不设限；候选过期或未生效只淘汰该候选。
7. 在满足收件人与时段的已识别候选中选择强度最高者；强度相同时依次比较生效时刻、失效时刻、密钥标识与收件人，保证裁决结果不随候选排列顺序变化。
8. 没有任何已识别候选时拒绝，理由 no_recognized_confirmation_method；有已识别候选但都不可用时拒绝，理由 no_usable_confirmation_candidate。
9. 确认成功时判定带上选中的方法、密钥标识、主体标识、候选位置与确认时刻，理由为 confirmed；失败时给出理由且不改动任何已登记密钥。
10. 密钥登记与撤销：空密钥标识返回 ErrInvalidRequest；重复登记成功；撤销未登记密钥返回 ErrKeyNotRegistered。
11. 统计需要给出评估次数、确认次数、拒绝次数、已登记密钥数以及各确认方法被选中次数；整单失败与候选不可用都计入拒绝次数。
12. 快照必须保留收件人、已登记密钥、统计与各方法计数；Restore 拒绝空载荷或损坏载荷，返回 ErrBadSnapshot，且现有密钥与计数不变。

硬约束：裁决按固定强度顺序且结果不随候选排列变化（确定性/顺序）；持有者证明的密钥材料缺失一律整单失败关闭（失败关闭/原子）；同一断言的并发确认必须原子累计且结果一致（并发/原子）；快照往返后密钥登记与计数保持可用（快照/恢复）。

请交回同一条断言在候选顺序变化前后的选中方法、缺失密钥材料时的整单结论，以及每个候选各自时段边界上的确认结果。

## 运行方式

```bash
go test ./...
```
