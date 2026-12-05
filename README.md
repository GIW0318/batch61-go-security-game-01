# batch61-go-safety-net-11

模块路径：`gsb/batch61-go-safety-net-11`
包名：`task`
实现文件：`dhcp_binding_lease_guard.go`
用例目录：`tests/`

## 题面

接入交换机启用地址侦听后，信任端口上的租约学习与地址应答校验出现连锁异常：同一地址先由动态应答建立条目，随后非信任端口送来的应答仍被当成新条目写进绑定表；租约到期后条目还能通过地址应答校验；端口在信任与非信任之间切换后，新送达的应答仍按切换前的状态处理。地址侦听是接入认证的第一道防护。模块 gsb/batch61-go-safety-net-11 的文件 dhcp_binding_lease_guard.go 需要实现包名 task、核心类型 DhcpBindingLeaseGuard，负责端口信任配置、请求与应答分流、四元绑定学习与撤销、地址应答校验以及绑定快照。

公开接口：NewDhcpBindingLeaseGuard(cfg GuardConfig) *DhcpBindingLeaseGuard；Config() GuardConfig；SetNow(now time.Time)；SetTrusted(port string, trusted bool) error；IsTrusted(port string) bool；HandleDHCP(msg DhcpMessage) (Binding, error)；HandleARP(pkt ArpPacket) error；BindStatic(b Binding) error；ReleaseLease(ip, mac string) error；Lookup(ip string) (Binding, bool)；PurgeExpired() int；Stats() GuardStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. 端口标识为空返回 ErrInvalidRequest；未配置端口按非信任处理；重复设置同一信任状态视为成功，信任端口数量随配置变化。
2. 非信任端口只允许 DHCP 请求，请求不产生绑定也不计入丢弃；非信任端口送达的 DHCP 应答必须丢弃并返回 ErrUntrustedReply，同时累计丢弃数。
3. 只有信任端口送达的 DHCP 应答才能学习绑定；绑定同时记录地址、硬件地址、端口与虚拟局域网，绑定时刻取当前逻辑时刻，到期时刻按 BindingTTL 从绑定时刻推算。
4. 同一地址已有等效绑定时，新应答的硬件地址、端口或虚拟局域网任一不同即返回 ErrBindingConflict，先到条目保持原样，冲突计入统计；静态绑定与动态学习指向同一地址时静态条目优先，动态应答不得覆盖。
5. 同一地址、硬件地址、端口与虚拟局域网完全相同的应答视为续期，不新增条目；续期时到期时刻按本次应答时刻重算，逻辑时刻落在到期边界时按已过期处理。
6. 每端口与每虚拟局域网的绑定条目数受配置上限约束，超限返回 ErrBindingLimit，不淘汰已有条目；非正上限表示不限制。
7. 地址应答必须与活动绑定在地址、硬件地址、端口、虚拟局域网四个字段上逐项一致才放行，任一不符返回 ErrArpMismatch 并累计丢弃；过期条目立即失效。
8. 同一硬件地址短时出现在不同端口并指向同一地址时，只保留先完成学习的四元绑定，后到端口不得抢占该地址。
9. 租约释放按地址与硬件地址匹配删除动态绑定；不存在返回 ErrBindingNotFound，静态绑定返回 ErrStaticBinding。
10. 静态绑定由管理侧写入，字段必须齐全且四元一致；重复写入相同内容视为成功，静态绑定不随租约到期失效，也不参与清理。
11. 过期条目在查询与校验中立即失效，清理操作移除条目并累计已清理数；快照保留信任端口集合、全部绑定及到期时刻、静态标记与统计计数。
12. 恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变；快照不改变构造时确定的上限与租约时长。

硬约束：绑定学习与端口信任状态在同一临界区提交，同一地址的并发学习只能产生一个条目（并发/原子）；信任端口、绑定到期时刻与计数必须随快照往返（快照/恢复）；每端口与每虚拟局域网条目数必须封顶，超限失败关闭且不淘汰（上限/预算）；同一输入在任何调用顺序下得到相同绑定与相同判定（确定性）。

请交回动态与静态条目在同一地址上的取舍结果、租约释放后地址应答的结论，以及并发学习同一地址时的冲突计数。

## 运行方式

```bash
go test ./...
```
