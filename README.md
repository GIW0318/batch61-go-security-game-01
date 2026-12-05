# batch61-go-safety-auth-14

模块路径：`gsb/batch61-go-safety-auth-14`
包名：`task`
实现文件：`piv_slot_policy.go`
用例目录：`tests/`

## 题面

智能卡接入后出现密钥槽用途混用：同一张卡上，签名操作走到了认证槽，认证操作又走到了密钥管理槽；拔出卡片后重新插入，旧的口令验证状态仍被复用；失败次数达到上限的卡片在拔插后还能继续尝试。操作计数在并发请求下也对不上，部分槽位的剩余预算被多扣或漏扣。更严重的是，验证缓存的有效期与卡片在位状态被分开计算，拔插卡后缓存仍然命中，导致未验证的操作被放行。需要在模块 `gsb/batch61-go-safety-auth-14` 的文件 `piv_slot_policy.go` 中实现包名 `task`、核心类型 `PivSlotPolicy` 的密钥槽使用约束：在位状态、验证缓存、槽位用途与操作计数。

公开接口：NewPivSlotPolicy(cfg SlotConfig) *PivSlotPolicy；Config() SlotConfig；SetNow(now time.Time)；InsertCard(cardID string) error；RemoveCard() error；VerifyPIN(pin string) (PINStatus, error)；Authenticate(slot string) (AuthResult, error)；Sign(slot, digest string) (Signature, error)；ManageKey(slot, action string) error；SlotStatus(slot string) (SlotState, error)；Stats() SlotStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 卡片标识为空返回 ErrInvalidRequest；重复插入返回 ErrCardPresent；无卡时所有卡上操作返回 ErrNoCard。
2. 口令校验失败递增失败计数并返回 ErrPINInvalid，状态中给出剩余次数；达到上限后返回 ErrPINBlocked，之后即使口令正确也不放行。失败计数按卡片累计，成功后清零，但封锁后不再接受任何口令。
3. 口令校验成功后缓存验证状态并重置失败计数；缓存超过配置有效期后，认证、签名与密钥管理都返回 ErrNotVerified。
4. 验证缓存只认卡在位期间的状态；拔卡立即清空缓存，重新插入后即使缓存期限未到也必须重新验证。
5. 认证只能走认证用途槽，签名只能走签名用途槽，密钥管理只能走密钥管理用途槽；跨用途操作返回 ErrSlotPurpose，未知槽位返回 ErrSlotUnknown；密钥管理动作只接受 generate、import、delete，其他动作返回 ErrInvalidRequest。
6. 密钥管理槽不得用于签名，即使密钥材料与签名槽相同；用途判定必须先于密钥材料匹配。
7. 签名摘要为空返回 ErrInvalidRequest 且不增加签名计数。
8. 验证失败达到上限后，失败与封锁状态必须随卡片保留；拔出再插入不得清除封锁，也不得让缓存自动恢复。
9. 每次成功操作对该槽位的操作计数原子加一；并发操作不得丢失计数，也不得越过槽位预算。
10. 槽位操作计数达到配置上限后返回 ErrSlotBudget，操作不执行、计数不增加；非正上限表示不限制。预算判定必须在计数之前完成，被拒绝的操作不得占用预算。
11. 快照必须保留卡片标识、在位状态、验证缓存、失败计数、封锁标记与各槽操作计数；恢复后已封锁卡片仍封锁，已过期的缓存不得复活；Stats 返回在位状态、封锁标记、插入次数、验证次数、口令失败次数、认证、签名与密钥管理计数。
12. Restore 不接受空载荷或畸形载荷，返回 ErrBadSnapshot 且现有状态不变。

硬约束：同一槽位的并发操作必须原子计数，上限判定与计数递增不可分割（并发/原子）；验证缓存随卡在位状态生效，拔卡即清空（状态边界）；快照往返后封锁与缓存状态必须一致（快照/恢复）。

请交回跨槽操作与拔插卡后的验证结论、槽位预算耗尽时的计数，以及恢复后封锁卡片的行为。

## 运行方式

```bash
go test ./...
```
