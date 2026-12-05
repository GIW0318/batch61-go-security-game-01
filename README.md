# batch61-go-safety-net-10

模块路径：`gsb/batch61-go-safety-net-10`
包名：`task`
实现文件：`smtp_relay_authorizer.go`
用例目录：`tests/`

## 题面

邮件提交会话在未认证时把外部域收件人放进了接受集合，数据阶段照常开始；同一会话里重复提交的收件人被计数两次，触发了本不该出现的名额拒绝；关闭会话后，之前建立的转发许可仍能被后续步骤取到。需要在模块 `gsb/batch61-go-safety-net-10` 的文件 `smtp_relay_authorizer.go` 中实现包名 `task`、核心类型 `SmtpRelayAuthorizer` 的逐收件人转发裁决：本地域登记、会话与发件人声明、认证状态、收件人裁决与数据阶段准入。

公开接口：NewSmtpRelayAuthorizer(cfg RelayConfig) *SmtpRelayAuthorizer；Config() RelayConfig；AddLocalDomain(domain string) error；LocalDomains() []string；OpenSession(sessionID, clientID string) (SessionState, error)；DeclareSender(sessionID, sender string) (SenderVerdict, error)；Authenticate(sessionID, assertion string) (AuthState, error)；AddRecipient(sessionID, recipient string) (RecipientVerdict, error)；Recipients(sessionID string) ([]string, error)；BeginData(sessionID string) (DataPermit, error)；CloseSession(sessionID string) error；Session(sessionID string) (SessionState, bool)；Stats() RelayStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 本地域归一化为小写并去掉末尾点，空值返回 ErrInvalidRequest，重复登记视为成功；LocalDomains 按字典序返回。
2. 会话标识与提交方标识必须非空，重复打开返回 ErrSessionExists；新会话阶段为 connected。
3. 发件人必须是“本地部分@域”形式且域非空，地址按小写归一，否则返回 ErrInvalidRequest；发件人只能声明一次，重复声明同一地址视为成功，改声明另一地址返回 ErrSenderAlreadySet。
4. Authenticate 必须在发件人声明之后，断言值非空否则返回 ErrInvalidRequest；认证成功后会话进入已认证状态，重复认证视为成功且只计一次。
5. AddRecipient 要求已声明发件人；收件人必须是“本地部分@域”形式，地址按小写归一，空值或缺少域返回 ErrInvalidRequest；会话进入收件人阶段。
6. 本地域收件人在会话名额未满时一律接受；非本地域收件人只有已认证会话才接受，未认证时逐条拒绝并累计拒绝数，不影响已接受的收件人。
7. 发件人域属于本地域并不构成转发许可：未认证会话向外部域投递仍逐条拒绝。
8. 同一会话重复收件人只记一次，第二次返回重复标记，不增加收件人数量与接受计数。
9. 每个会话的去重收件人数受 MaxRecipientsPerSession 限制，超过返回 ErrRecipientBudget，已接受项不变；非正上限表示不限制。
10. BeginData 只在至少有一个已接受收件人时成功并返回按接受先后顺序排列的接受列表，否则返回 ErrNoRecipients；全部收件人都被拒绝时同样不得进入数据阶段。
11. CloseSession 终止会话并清除其收件人与转发许可，重复关闭返回 ErrSessionNotFound；关闭后再次使用该会话返回 ErrSessionNotFound；阶段取 connected 与 data，Stats 返回会话数、认证数、接受数、拒绝数与重复数。
12. 快照保留配置、本地域、会话、认证状态、收件人、接受集合与阶段；恢复后逐收件人裁决继续，空载荷或不可识别载荷返回 ErrBadSnapshot 且现有状态不变。

硬约束：同一会话的并发添加收件人必须原子去重，每个地址只记一次（并发/原子）；逐收件人裁决相互独立，一个拒绝不影响其余（幂等/顺序）；收件人上限是硬上限（上限/预算）；快照恢复不得残留已关闭会话的转发许可（快照/恢复）。

请交回一次混合收件人裁决的接受与拒绝计数、重复收件人的去重结果，以及快照恢复后的已接受列表；不得改动随附检查、跳过或按固定输入写死，只做本地实现且仅依赖标准库。

## 运行方式

```bash
go test ./...
```
