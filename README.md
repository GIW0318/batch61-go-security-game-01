# batch61-go-game-dev-15

模块路径：`gsb/batch61-go-game-dev-15`
包名：`task`
实现文件：`treasure_map_assembler.go`
用例目录：`tests/`

## 题面

同一张藏宝图的两份残片从不同来源先后交上来，集齐计数却被加了两次，图卷提前进入了解算；解算输入错误后，已经集齐的残片被清空，下一次连重新解算的机会都没有；已经领取过的图卷再次被残片触发时，状态又回到了集齐。范围是 `gsb/batch61-go-game-dev-15` 的 `treasure_map_assembler.go`，包名 `task`，核心类型 `TreasureMapAssembler`，负责图卷登记、残片归并、集齐判定、坐标解算、重复折算、领取与状态快照。

公开接口：NewTreasureMapAssembler(cfg TreasureConfig) *TreasureMapAssembler；Config() TreasureConfig；AddScroll(scrollID string, required int) error；Submit(fragment Fragment) (ScrollInfo, error)；Solve(scrollID string, code string) (SolveResult, error)；Claim(scrollID string) (ScrollInfo, error)；Scroll(scrollID string) (ScrollInfo, bool)；Fragments(scrollID string) []Fragment；Stats() TreasureStats；Reset() error；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 配置要求 FragmentsPerScroll 与 MaxSolveAttempts 为正，否则 AddScroll、Submit、Solve 返回 ErrInvalidConfig；图卷编号必须非空，所需残片数必须为正且不超过单图卷上限，否则返回 ErrInvalidScroll；重复图卷返回 ErrScrollExists。
2. 图卷从缺片状态开始，残片编号必须是 1 到所需数量的整数，来源与符文必须非空；未知图卷返回 ErrScrollNotFound，越界编号返回 ErrFragmentOutOfRange，其他非法残片返回 ErrInvalidFragment。
3. Submit 成功加入一个新编号的残片后集齐计数加一；当且仅当集齐计数达到所需数量时图卷进入已集齐状态。
4. 同一图卷同一编号的残片重复提交只算一次，集齐计数不变，重复次数单独记录；同一残片来自两个来源时保留首次提交的来源与符文，后到的只折算为探索记录。
5. Fragments 按残片编号升序返回；未知图卷返回空结果。
6. Solve 只接受已集齐图卷；缺片返回 ErrNotComplete，已解算返回 ErrAlreadySolved，已领取返回 ErrAlreadyClaimed。
7. 每次进入解算都消耗一次尝试；尝试次数达到 MaxSolveAttempts 后返回 ErrSolveBudget，图卷保持已集齐且残片保留，失败关闭，不再接受新的解算输入。
8. 解算码必须等于按残片编号升序拼接的符文；不匹配返回 ErrSolveMismatch，图卷保持已集齐且可再次解算，残片不得清空。
9. 解算成功时图卷进入已解算，X 与 Y 坐标由解算码确定性导出并落在 0 到 999 之间；相同残片集合得到相同坐标。
10. Claim 只接受已解算图卷；已集齐未解算返回 ErrNotSolved，重复领取返回 ErrAlreadyClaimed；领取后图卷保持已领取，再次集齐残片不得把状态退回已集齐。
11. 快照必须保留全部图卷、所需数量、残片编号/来源/符文、集齐计数、解算尝试次数、坐标、状态与重复次数；恢复后从原状态继续；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变。
12. Reset 清空全部图卷、残片、解算尝试与重复计数，回到没有任何图卷的初始状态。

硬约束：幂等/顺序（同一残片重复提交只计一次，解算按编号升序拼接）；上限/预算（单图卷残片数与解算尝试次数都有上限，达到上限必须失败关闭）；并发/原子（同一残片的并发提交只能产生一次集齐计数）；快照/恢复（图卷状态、尝试次数与残片内容必须随快照往返）。

请交回重复残片提交前后的集齐计数与重复次数、解算失败后再次解算的尝试序号，以及领取后再次提交残片时的图卷状态。

## 运行方式

```bash
go test ./...
```
