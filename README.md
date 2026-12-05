# batch61-go-game-other-02

模块路径：`gsb/batch61-go-game-other-02`
包名：`task`
实现文件：`codex_discovery_registry.go`
用例目录：`tests/`

## 题面

图鉴条目在修订后出现三类异常：在区域完成判定的同一帧把最后一条目改版，区域仍保持完成；同一来源接连点亮多个条目时，每个条目都把该来源重复计数，来源数虚高；已进入待重新确认的条目仍被算作当前修订的完成项，区域完成度提前满格。玩家看到的条目状态、来源数与区域完成因此互相矛盾，也无法判断某次修订之后哪些发现仍然有效。需要在模块 gsb/batch61-go-game-other-02 的文件 codex_discovery_registry.go 中实现包名 task、核心类型 CodexDiscoveryRegistry 的图鉴发现登记：条目登记、条目修订、来源登记、确认、区域完成判定与快照恢复。

公开接口：NewCodexDiscoveryRegistry(cfg CodexConfig) *CodexDiscoveryRegistry；Config() CodexConfig；SetFrame(frame uint64) error；Frame() uint64；RegisterEntry(entryID, region string) error；ReviseEntry(entryID string) (int, error)；Discover(entryID, sourceID string) error；Confirm(entryID string) error；EntryStatus(entryID string) (CodexEntryInfo, bool)；RegionStatus(region string) RegionStatus；Regions() []string；Stats() CodexStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：1) SetFrame 只允许前进或停留，回退返回 ErrFrameOrder；每帧来源登记数在帧变化时清零，帧号只由该接口推进。2) RegisterEntry 要求条目与区域标识非空，否则 ErrInvalidRequest；重复条目返回 ErrEntryExists；新条目修订为一、已确认修订为零、状态未发现。3) ReviseEntry 只接受已登记条目，未知条目返回 ErrEntryNotFound；修订号加一；已发现或已确认条目转为待重新确认，未发现条目保持未发现；返回新修订号。4) Discover 要求条目存在、来源非空，否则分别返回 ErrEntryNotFound 与 ErrInvalidRequest；同一来源对同一条目重复登记只计一次，不占额外名额。5) 单条目来源数受 MaxSourcesPerEntry 限制，超限返回 ErrSourceBudget；每帧新登记数受 MaxRegistrationsPerFrame 限制，超限返回 ErrFrameBudget；被拒绝的登记不得改变状态、来源数与计数。6) 同一来源覆盖多个条目时，每个条目各自记录该来源一次，来源数按条目分别计算，不能跨条目累计。7) 未发现条目首次登记来源后转为已发现；已确认条目再次登记新来源保持已确认；待重新确认条目登记来源仍保持待重新确认。8) Confirm 只接受已发现或待重新确认的条目，未发现返回 ErrNotDiscovered；确认后状态为已确认且已确认修订等于当前修订，重复确认视为成功。9) 区域完成只在区域内每一条目都处于已确认且已确认修订等于当前修订时成立；存在待重新确认或未发现条目时区域必须为未完成。10) RegionStatus 统计条目数、已确认、待重新确认与未发现数并给出完成标记；未知区域条目数为零且未完成；Regions 按区域名升序返回。11) Stats 统计条目、已发现、待重新确认、已确认、区域数、已完成区域数与当前帧；EntryStatus 只读返回单条目记录。12) 快照必须保留配置、帧号、条目、修订、来源与已确认修订；恢复后待重新确认不得自动转为已确认，帧号可继续前进；Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有内容不变。

硬约束：同一来源对同一条目重复登记只计一次，重复确认不改变状态（幂等）；区域完成按条目当前修订稳定判定，条目枚举与区域列表按标识排序（顺序）；单条目来源数与每帧登记数受上限约束，超限失败关闭（上限/预算）；快照往返必须保留修订与待重新确认状态（快照/恢复）。请交回区域最后一条目改版前后的完成标记、同一来源覆盖两条目时的来源计数，以及待重新确认条目的区域完成结论。

## 运行方式

```bash
go test ./...
```
