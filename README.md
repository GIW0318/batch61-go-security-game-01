# batch61-go-safety-net-07

模块路径：`gsb/batch61-go-safety-net-07`
包名：`task`
实现文件：`dhcp_snooping_binding.go`
用例目录：`tests/`

## 题面

接入侧连续出现地址错配：同一硬件地址在两个端口上先后拿到绑定，后到的确认把先前的绑定覆盖掉；非信任端口发出的地址下发报文也被写进了绑定表；绑定表满额后新确认仍然成功，却挤掉了仍在租期内的旧项。需要在模块 `gsb/batch61-go-safety-net-07` 的文件 `dhcp_snooping_binding.go` 中实现包名 `task`、核心类型 `DhcpSnoopingBinding` 的端口信任与地址租约绑定：信任端口登记、提议与确认配对、绑定建立与到期清理。

公开接口：NewDhcpSnoopingBinding(cfg SnoopingConfig) *DhcpSnoopingBinding；Config() SnoopingConfig；SetNow(now time.Time)；TrustPort(port string) error；UntrustPort(port string) error；IsTrusted(port string) bool；Offer(pkt LeasePacket) (PacketVerdict, error)；Ack(pkt LeasePacket) (PacketVerdict, error)；Binding(hardwareAddr string) (LeaseBinding, bool)；Bindings() []LeaseBinding；Release(hardwareAddr string) error；Expire() int；Stats() SnoopingStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 端口标识必须非空；硬件地址必须能解析为六段硬件地址；地址必须是合法 IP；租期至少 1 秒；任一不合法返回 ErrInvalidRequest，且不改变任何状态。
2. TrustPort 登记信任端口，重复登记视为成功；IsTrusted 查询信任状态；UntrustPort 只对已登记端口生效，端口标识为空返回 ErrInvalidRequest，未登记返回 ErrPortUnknown。
3. 非信任端口上的提议与确认一律丢弃：返回带丢弃标记的结果（Accepted 为 false、Dropped 为 true），不建立待配对项、不建立绑定，并累加丢弃计数。
4. 信任端口上的提议只登记待配对项，不直接建立绑定（Accepted 为 true）；同一端口与同一硬件地址再次提议时，用最新的地址和租期覆盖待配对项。
5. 确认必须有对应的待配对项，否则返回 ErrNoPendingOffer；确认中的地址与待配对项不一致返回 ErrOfferMismatch，待配对项保留。
6. 地址与租期匹配的确认建立绑定，记录端口、硬件地址、地址、代际 1 与到期时刻；绑定建立后清除待配对项。
7. 接受项落在实际入端口上；报文里携带的声称端口只作参考，与入端口不一致时以入端口为准。
8. 同一硬件地址已经绑定在另一个端口时，新确认返回 ErrAddressConflict，不建立第二条绑定，并累加冲突计数。
9. 重复确认同一端口与同一地址时返回既有绑定，不新增绑定，也不提升代际。
10. 绑定总数受 MaxBindings 限制；满额时新确认返回 ErrBindingBudget，既有绑定不受影响；非正上限表示不限制。
11. Release 按硬件地址解除绑定，未知地址返回 ErrBindingNotFound；Expire 在当前时刻清理到期绑定并返回清理数量；Binding 与 Bindings 只返回未到期绑定，Bindings 按硬件地址字典序返回；Stats 返回信任端口数、待配对项数、绑定数、丢弃数与冲突数。
12. 快照必须保留信任端口、待配对项、绑定、当前时刻与上限配置；恢复后到期判断与代际继续，空载荷或不可识别载荷返回 ErrBadSnapshot 且现有状态不变。

硬约束：并发提议与确认必须原子完成，同一待配对项只能产生一条绑定（并发/原子）；绑定表满额必须拒绝而不是覆盖有效项（上限/预算）；到期只由当前时刻与租期决定（确定性/顺序）；快照恢复不得复活已清理的绑定（快照/恢复）。

请交回非信任端口的丢弃计数、满额时的拒绝结果，以及快照恢复后绑定的到期时刻核对；不得改动随附检查、跳过或按固定输入写死，只做本地实现且仅依赖标准库。

## 运行方式

```bash
go test ./...
```
