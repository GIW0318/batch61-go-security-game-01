# batch61-go-game-dev-02

模块路径：`gsb/batch61-go-game-dev-02`
包名：`task`
实现文件：`mail_claim_coordinator.go`
用例目录：`tests/`

## 题面

邮件附件在领取和到期之间出现数量对不上：一封邮件在到期帧收到最后一次领取，系统先按到期把附件整体退回，领取因此失败；部分附件已经被领走的邮件到期时整封被回滚，已领附件又出现在发件方；对已经领完的邮件再次提交领取，附件数量被扣成负数。玩家无法确认哪些附件到手，发件方也无法确认退回数量。需要在模块 gsb/batch61-go-game-dev-02 的文件 mail_claim_coordinator.go 中实现包名 task、核心类型 MailClaimCoordinator 的邮件附件领取：邮件投递、已读标记、按槽位领取、到期退回与快照恢复。

公开接口：NewMailClaimCoordinator(cfg MailConfig) *MailClaimCoordinator；Config() MailConfig；SetFrame(frame uint64)；Frame() uint64；Deliver(mailID, senderID, recipientID string, expireFrame uint64, attachments []AttachmentSpec) (MailItem, error)；MarkRead(mailID string) error；Claim(requestID, mailID, attachmentID string, quantity int) (ClaimResult, error)；Inspect(mailID string) (MailItem, bool)；ReturnExpired() int；Stats() MailStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：1) 投递时邮件标识、发件方、收件方为空，或附件列表为空、附件标识重复、单封附件数超过 MaxSlots、任一数量不为正，都返回 ErrInvalidRequest 且不落邮件；邮件标识重复返回 ErrMailExists。2) 投递成功的邮件状态为未读，记录发件方、收件方、到期帧与每个附件槽的原始、已领数量；到期帧必须大于当前帧。3) MarkRead 把未读邮件转为已读；邮件标识为空返回 ErrInvalidRequest；已读或部分领取的邮件再次标记视为成功且状态不变；已退回邮件返回 ErrMailReturned；邮件不存在返回 ErrMailNotFound。4) 领取时请求号、邮件标识或附件标识为空，或数量不为正返回 ErrInvalidRequest；邮件不存在返回 ErrMailNotFound；附件槽不存在返回 ErrAttachmentNotFound；邮件已退回返回 ErrMailReturned。5) 领取数量超过该槽剩余数量必须返回 ErrInsufficientQuantity，且邮件数量、状态与请求号记录都不改变，不得把数量扣成负数。6) 领取成功只扣减目标附件槽的剩余数量，不触碰其他槽；槽被领完时标记为已领完，全部槽领完时邮件状态转为已领完，部分槽领完时转为部分领取。7) 同一领取请求号只结算一次，重复提交返回首次领取结果并把重放标记置为真，不再次扣减；不同请求号分别结算。8) 每帧成功领取的条数受 MaxClaimsPerFrame 限制，超过后新的领取返回 ErrFrameBudget 且不扣减；SetFrame 推进帧号时把该帧已领取条数清零，非正上限表示不限制。9) 到期只由帧号判定：当前帧严格大于邮件到期帧时，邮件转为已退回；未领取的附件按槽退回发件方并计入退回数量，已领取的数量保留为领取记录，已领完的邮件不产生退回。10) ReturnExpired 处理当前帧下所有已过到期帧的未退回邮件并返回处理封数；已退回邮件不重复处理；未到期邮件保持不变。11) Stats 统计邮件总数、未读、已读、部分领取、已领完、已退回、已领数量、已退回数量与当前帧；Inspect 只读返回邮件状态与各附件槽的原始、已领与剩余数量。12) 快照必须保留配置、当前帧、邮件状态、附件槽数量、领取请求号记录与帧内领取计数；恢复后已退回邮件不得重新可领，重复请求号仍返回首次结果；Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有内容不变。

硬约束：单次领取要么扣减成功要么完全不改邮件，并发领取不能把同一槽扣成负数（并发/原子）；同一请求号只结算一次（幂等/顺序）；附件槽数与单帧领取条数受上限约束（上限/预算）；到期帧与领取请求同帧到达时先结算领取再判定到期，剩余为空则不退回（帧序）。请交回到期帧上的最后一次领取结论、部分领取邮件到期后的退回数量，以及已领完邮件再次领取的槽剩余。

## 运行方式

```bash
go test ./...
```
