# batch61-go-game-dev-17

模块路径：`gsb/batch61-go-game-dev-17`
包名：`task`
实现文件：`item_binding_guard.go`
用例目录：`tests/`

## 题面

物品在拾取后仍能进入交易报价，装备后交易资格没有立刻失效，报价单里的物品被绑定后还能整单成交，邮件附件里也出现了已经绑定的物品。同一件物品在拾取、装备与成交之间反复流转，绑定来源与交易资格开始互相矛盾，下游只能靠人工猜测哪一次触发才算数。需要在模块 `gsb/batch61-go-game-dev-17` 的文件 `item_binding_guard.go` 中实现包名 `task`、核心类型 `ItemBindingGuard` 的绑定裁决：登记物品、按触发点绑定、维护交易资格、处理报价单与邮件附件，并提供快照恢复。

公开接口：NewItemBindingGuard(cfg BindingConfig) *ItemBindingGuard；Config() BindingConfig；RegisterItem(itemID, ownerID string) error；Bind(itemID, source, requestID string) (BindingRecord, error)；BindFrame(itemID string, sources []string, frame int64, requestID string) (BindingRecord, error)；Binding(itemID string) (BindingRecord, bool)；TradeEligible(itemID string) bool；Unbind(itemID string) error；Owner(itemID string) (string, error)；CreateOffer(offerID, fromOwner, toOwner string, itemIDs []string) (TradeOffer, error)；CommitOffer(offerID string) (TradeOffer, error)；CancelOffer(offerID string) error；AttachToMail(mailID, itemID string) error；Stats() BindingStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 物品标识与归属标识都必须非空，重复登记返回 ErrItemExists；未知物品统一返回 ErrItemUnknown。
2. 触发点只能是 pickup、equip、trade 三个值之一，绑定请求号必须非空；非法值返回 ErrInvalidRequest。
3. 同一物品第一次绑定后不可回到未绑定；任何解绑请求都返回 ErrUnbindForbidden，绑定记录与归属保持不变，绑定来源只认第一次，后续触发不得覆盖。
4. 同一请求号重复提交返回首次绑定记录且不新增计数；不同请求号再次绑定已绑定物品时也返回首次记录，来源与绑定帧都不得改写。
5. 同一帧同时到达拾取绑定与装备绑定、或装备绑定与交易绑定时，按拾取、装备、交易的固定先后只记录一个来源，绑定帧取该帧；同一帧内重复出现同一触发点只按一次处理。
6. 绑定生效的同一时刻交易资格失效：TradeEligible 对已绑定物品必须返回 false，对未绑定且存在的物品返回 true。
7. 报价单必须校验发起方归属、接收方标识、物品数量上限与物品互不重复；物品数量为零或超过 MaxOfferItems 都视为非法，任一物品不属于发起方、已绑定或不存在时整单拒绝，不留下报价单。
8. 报价单标识不得重复，重复创建返回 ErrOfferExists；超出 MaxOfferItems 返回 ErrOfferLimit。
9. 提交报价单要么把所有物品一起绑定并转移归属，要么全部保持原样；成功后报价单状态为 committed，物品来源记为 trade。
10. 已取消或已提交的报价单再次提交返回 ErrOfferClosed；未知报价单返回 ErrOfferUnknown，取消也会报同一错误。
11. 邮件标识必须非空；已绑定物品放入邮件附件必须拒绝并返回 ErrItemBound；未绑定物品可以附到邮件，同一邮件内的附件数量受 MaxMailItems 限制，同一物品重复附到同一邮件返回 ErrInvalidRequest。
12. 快照必须保留构造配置、全部物品、绑定记录、报价单状态与邮件附件关系；恢复后已绑定物品不得重新可交易，已提交报价单不得回到打开状态。

硬约束：绑定记录与交易资格失效必须在同一状态迁移中完成；同一请求号与同一物品的并发绑定只能产生一条记录；报价单提交必须整体生效，不允许一半物品换了归属；同帧多触发点、报价单物品顺序与附件顺序都必须确定。

请交回物品绑定前后的交易资格、报价单提交后的归属变化、同一物品在不同触发点之间的来源裁决，以及恢复快照后已绑定物品的附件结论。

## 运行方式

```bash
go test ./...
```
