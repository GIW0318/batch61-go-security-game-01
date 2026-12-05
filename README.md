# batch61-go-safety-net-01

模块路径：`gsb/batch61-go-safety-net-01`
包名：`task`
实现文件：`nts_cookie_exchange.go`
用例目录：`tests/`

## 题面

时间同步的认证服务在密钥建立后按会话发放一次性 Cookie 凭据，运行一段时间后出现三类异常：同一个 Cookie 被两台对端先后拿去请求，服务端两次都接受；Cookie 池已经发空，服务端却把早先核销过的编号重新发了出来；关联的密钥标识已经更换，旧 Cookie 仍能被新关联拿去使用。范围是 `gsb/batch61-go-safety-net-01` 的 `nts_cookie_exchange.go`，包名 `task`，核心类型 `NtsCookieExchange`，负责关联登记、按代际发放一次性 Cookie、核销与代际轮换。所有时间判断只使用模块内的显式时钟，不读取真实时间。

公开接口：
NewNtsCookieExchange(cfg CookieConfig) *NtsCookieExchange
Config() CookieConfig
SetNow(now time.Time)
Associate(associationID, serverKeyID string) error
IssueCookies(associationID string, count int) ([]Cookie, error)
Redeem(associationID, cookieID string) (RedeemResult, error)
RotateGeneration(associationID string) (int, error)
Lookup(cookieID string) (Cookie, bool)
Stats() CookieStats
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. 关联标识与服务端密钥标识都必须非空；同一关联重复登记且密钥一致视为成功，密钥不一致返回 ErrKeyMismatch，未知关联返回 ErrAssociationNotFound。
2. IssueCookies 的数量必须为正；本次数量加上该关联当前代际已发放数量超过 PoolSize 时整批拒绝并返回 ErrCookieBudget，不得只发一部分，也不得提前占用预算。
3. 成功发放的每个 Cookie 都带非空且在该关联内唯一的 CookieID、当前代际、发放时刻和到期时刻；到期时刻等于发放时刻加 CookieTTL，新 Cookie 的 Used 为 false；已过期的记录仍然可以查询，但不得再次核销。
4. 核销要求关联与 Cookie 标识都非空；Cookie 必须属于该关联，跨关联提交按 ErrCookieNotFound 处理；未知 Cookie 同样返回 ErrCookieNotFound。
5. 同一 Cookie 只能核销一次，第二次核销返回 ErrCookieUsed；核销成功返回 CookieID、关联、代际和核销时刻，并把 Used 置为 true。
6. 到达到期时刻的 Cookie 返回 ErrCookieExpired，到期边界按已经过期处理；只有核销时刻早于到期时刻才允许成功。
7. RotateGeneration 把当前代际加一并返回新代际；旧代际已发放未核销的 Cookie 在 GenerationGrace 内仍可核销，新代际重新获得完整 PoolSize 预算。
8. 旧代际在宽限结束后一律返回 ErrCookieExpired；宽限从轮换时刻起算，逻辑时钟达到轮换时刻加 GenerationGrace 时宽限结束，边界按已结束处理，旧代际 Cookie 在宽限内被核销不得把宽限终点后移。
9. 某个代际的 Cookie 全部发放并核销后，该代际预算视为耗尽，再次发放必须返回 ErrCookieBudget，不得回收已核销编号或复用旧编号。
10. 同一 Cookie 被并发提交时只能有一个核销成功，其余必须按 ErrCookieUsed 拒绝；发放编号在关联与代际内按顺序唯一。
11. Lookup 只按 CookieID 返回记录与是否存在；Stats 返回关联数、累计发放数、累计核销数、未核销数和轮换次数；快照必须保留关联、密钥标识、代际、发放预算、逻辑时钟、全部 Cookie 与 Used 标记，恢复后下一次轮换从原代际继续递增，恢复后的关联仍按原密钥标识校验；Config 返回构造时的配置；Restore 拒绝空载荷或无法识别的载荷并保持现有状态。

硬约束：同一 Cookie 的并发核销只能成功一次（并发/原子）；代际、已发放数量、Used 标记与核销记录必须随快照往返，恢复后不得把已核销 Cookie 变回可核销（快照/恢复）；Cookie 一次性使用且代际只增不减（幂等/顺序）；每个代际按 PoolSize 失败关闭，预算耗尽不得回收（上限/预算）。

请交回同一 Cookie 二次提交的拒绝结果、代际轮换后旧 Cookie 的可用区间，以及池耗尽时的发放计数。

## 运行方式

```bash
go test ./...
```
