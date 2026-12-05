# batch61-go-safety-other-01

模块路径：`gsb/batch61-go-safety-other-01`
包名：`task`
实现文件：`anonymous_credential_nullifier.go`
用例目录：`tests/`

## 题面

匿名凭据在两个验证方之间开始出现重复出示：同一凭据在同一验证方连续出示两次都返回成功，两个验证方各自登记的标识还会互相覆盖；签发密钥轮换后，旧凭据在新轮次仍被当作有效；撤销记录更新后，尚未出示的凭据仍能通过。验证方范围退役后，已登记的出示标识也一起丢失，下游无法再判断某次出示是否已经发生过。模块 gsb/batch61-go-safety-other-01 的文件 anonymous_credential_nullifier.go 需要实现包名 task、核心类型 AnonymousCredentialNullifier，负责验证方范围登记与退役、凭据签发、签发密钥轮换、轮次推进、撤销、一次性出示标识登记与状态快照。

公开接口：NewAnonymousCredentialNullifier(cfg NullifierConfig) *AnonymousCredentialNullifier；Config() NullifierConfig；CreateScope(scopeID string) error；RetireScope(scopeID string) error；ScopeState(scopeID string) (Scope, bool)；IssueCredential(credentialID, holder string) (Credential, error)；CredentialState(credentialID string) (Credential, bool)；RotateIssuerKey() (int, error)；AdvanceRound() int；RevokeCredential(credentialID string) error；Present(credentialID, scopeID string) (Nullifier, error)；Presentation(credentialID, scopeID string) (Nullifier, bool)；Stats() NullifierStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 范围标识非空；重复范围返回 ErrScopeExists；范围数量达到 MaxScopes 返回 ErrScopeLimit；未知范围返回 ErrScopeNotFound；新范围处于活动状态并记录创建轮次；各项非正上限不限制。
2. 退役范围任何出示返回 ErrScopeRetired，先于重放判定；重复退役同一范围视为成功；已登记的出示标识与计数保留，查询仍返回原标识。
3. 凭据标识与持有者都不能为空；重复凭据返回 ErrCredentialExists；签发时记录当前轮次与当前密钥代际，状态为可出示。
4. 轮次从一初始，推进只增不减并返回新轮次；出示标识记录首次出示发生时的轮次。
5. 出示要求凭据与范围都存在，未知凭据返回 ErrCredentialNotFound，未知范围返回 ErrScopeNotFound；出示标识由凭据与验证方范围共同决定，同一凭据在同一范围只有一个标识，不同范围的标识互不影响；标识值稳定，不随轮次推进、重复查询或快照恢复而变化。
6. 同一凭据在同一范围的第二次出示返回 ErrAlreadyPresented，不新增标识，不增加已出示范围数；已登记标识永久保留。
7. 撤销按凭据编号生效，尚未出示的凭据立即不能出示，已出示标识不因撤销被删除；重复撤销同一凭据视为成功；撤销未知凭据返回 ErrCredentialNotFound；撤销计数随首次撤销增加。
8. 每范围出示尝试总数受 MaxAttemptsPerScope 限制，重放与失败同样计数；达到上限后新的出示返回 ErrAttemptBudget，不再进入后续判定。
9. 每个范围成功登记的标识数受 MaxNullifiersPerScope 限制；已登记同一标识的重放优先返回 ErrAlreadyPresented，不占用新名额；超出标识上限返回 ErrScopeNullifierLimit。
10. 签发密钥轮换推进代际；旧代际凭据只能在原轮次窗口内出示，窗口按轮换发生的轮次加 WindowRounds 计算，超出返回 ErrCredentialExpired；轮换之后签发的凭据使用新代际。
11. 出示与凭据状态变更在同一临界区完成，并发出示同一凭据同一范围只能成功一次；统计返回范围数、活动范围数、凭据数、撤销数、标识数、尝试数、轮次与密钥代际。
12. 快照保留范围、凭据、出示标识、撤销标记、轮次、密钥代际及轮换轮次；恢复不接受空或无法识别载荷，返回 ErrBadSnapshot 且现有状态不变。

硬约束：并发出示同一凭据同一范围只能登记一个标识，失败方必须看到已出示结论（并发/原子）；出示标识、撤销标记、轮次与轮换轮次必须随快照往返，恢复后重放仍然被拒（快照/恢复）；每范围尝试数与标识数封顶，超限失败关闭（上限/预算）；标识值只由凭据与范围决定，同一输入在任何调用顺序下得到相同值（确定性）。

请交回同一凭据重复出示、撤销前后与密钥轮换窗口的判定，以及并发出示同一标识时的成功计数。

## 运行方式

```bash
go test ./...
```
