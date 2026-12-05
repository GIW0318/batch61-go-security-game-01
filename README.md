# batch61-go-safety-auth-03

模块路径：`gsb/batch61-go-safety-auth-03`
包名：`task`
实现文件：`relay_state_courier.go`
用例目录：`tests/`

## 题面

依赖方收到的中继状态在回执中偶尔被改写成另一个地址的值，认证失败的回执仍把原值带回，同一请求标识的第二个回执又取到了同一份中继状态，超过长度上限的值被截断后继续登记。这些现象让依赖方无法确认回传值是否逐字节保真，也无法确认一份中继状态是否只被使用一次。需要在模块 gsb/batch61-go-safety-auth-03 的文件 relay_state_courier.go 中实现包名 task、核心类型 RelayStateCourier 的中继状态投递：目标白名单、按请求标识登记、逐字节回传、错误回执丢弃、单次消费与按逻辑步回收。

公开接口：NewRelayStateCourier(cfg CourierConfig) *RelayStateCourier；Config() CourierConfig；SetStep(step uint64)；Step() uint64；SetWhitelist(targets []string) error；Whitelist() []string；Register(requestID, value, target string, ttlSteps int) (RelayRecord, error)；Consume(requestID, target string, success bool) (RelayRecord, error)；Inspect(requestID string) (RelayRecord, bool)；PurgeExpired() int；Stats() CourierStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：1) 白名单必须非空、不含空白项、不含重复项，否则返回 ErrInvalidRequest 且保留原白名单；白名单匹配按完整字符串逐字节比较，空白与大小写都参与比较。2) 登记时请求标识为空、目标为空或存活步数不为正，返回 ErrInvalidRequest 且不落记录。3) 目标不在白名单时返回 ErrTargetNotAllowed，且不落记录。4) 值的字节长度超过 MaxValueBytes 时返回 ErrRelayValueTooLong，不得截断后继续登记，也不得留下记录；非正上限表示不限制。5) 登记成功的记录保存原值、目标、待回传状态、登记步与到期步；同一请求标识再次登记返回 ErrRequestExists，原记录保持不变。6) 待回传记录数受 MaxRecords 限制，达到上限时新登记返回 ErrRelayBudget 且不落记录；已消费、已丢弃、已到期的记录不占用名额，非正上限表示不限制。7) 消费时请求标识不存在返回 ErrRequestNotFound；目标与登记目标不一致返回 ErrTargetMismatch 且记录保持待回传；成功回执按逐字节原值返回并把记录标记为已消费。8) 失败回执必须丢弃记录，不得把原值带回，之后查询只能看到已丢弃状态。9) 同一请求标识的第二个回执必须返回 ErrRequestAlreadyConsumed，不得再次取出中继状态。10) 记录在逻辑步达到到期步时转为已到期，消费返回 ErrRelayExpired；到期只读 SetStep 注入的步，不读系统时钟。11) 目标只有大小写或末尾斜杠不同时不算同一白名单项，必须按不同目标处理。12) PurgeExpired 删除已到期记录并返回删除数量；Stats 以待回传记录当前数统计 Pending，以进入终态的次数统计已消费、已丢弃与已到期，并统计当前保留记录总数、占用字节与当前步，清理只减少记录总数与占用字节，不改变三个终态计数；快照保留配置、白名单、逻辑步与全部记录，恢复后状态一致；Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有内容不变。

硬约束：同一记录只能被一个回执消费，并发消费只能有一个成功（并发/原子）；回传值必须逐字节保真，不转码、不裁剪、不重排（确定性）；超过长度上限必须失败关闭（上限/预算）；到期只由逻辑步决定（确定性）。请交回同一值登记与回传的逐字节比对结果、错误回执后记录的状态，以及同一请求标识第二次回执的结论。

## 运行方式

```bash
go test ./...
```
