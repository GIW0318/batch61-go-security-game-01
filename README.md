# batch61-go-safety-sys-10

模块路径：`gsb/batch61-go-safety-sys-10`
包名：`task`
实现文件：`verity_tree_guard.go`
用例目录：`tests/`

## 题面

只读卷的读取在校验边界上出现漏洞：叶子块被改写后仍返回旧内容；中间节点被替换后，同一子树下的其他块还能继续读；根哈希更新后，已经缓存的块没有再按新根裁决。范围是 gsb/batch61-go-safety-sys-10 的 verity_tree_guard.go，核心类型 VerityTreeGuard，负责卷创建、块写入、封卷建树、逐块校验、损坏隔离、根代际替换与审计。

公开接口：NewVerityTreeGuard(cfg VerityConfig) *VerityTreeGuard；Config() VerityConfig；SetNow(now time.Time)；CreateVolume(volumeID string, blockCount, blockSize int) error；WriteBlock(volumeID string, index int, data []byte) error；SealVolume(volumeID string) (RootInfo, error)；ReadBlock(volumeID string, index int) (ReadResult, error)；CorruptBlock(volumeID string, index int, data []byte) error；CorruptNode(volumeID string, nodeID int, hash string) error；ReplaceRoot(volumeID, rootHash string) error；Root(volumeID string) (RootInfo, bool)；DamageReport(volumeID string) []DamageRecord；Stats() VerityStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 卷标识非空；块数必须是二的幂且在配置上限内，块大小为正且不超过配置上限；重复卷返回 ErrVolumeExists，卷数超出配置上限返回 ErrVolumeBudget。
2. WriteBlock 只允许在封卷前调用，块号必须在范围内且数据长度等于块大小；封卷后写入返回 ErrVolumeSealed，越界返回 ErrBlockNotFound，长度不符返回 ErrInvalidRequest。
3. SealVolume 要求所有块都已写入，未写满返回 ErrIncompleteVolume；封卷计算叶哈希与各层内部哈希，根代际从一开始；重复封卷返回 ErrVolumeSealed。
4. 树高超过配置上限时封卷返回 ErrTreeDepth，卷保持未封状态；叶块编号从零开始，内部节点编号接在叶块之后，根为最后一号。
5. ReadBlock 要求卷已封；未封返回 ErrVolumeNotSealed；块号越界返回 ErrBlockNotFound；读取成功返回数据副本、校验节点数与是否命中缓存，缓存命中时节点数为零。
6. 每次读取先按块数据重算叶哈希并与树中记录比较；不一致时把该块标记为损坏、写审计记录并返回 ErrBlockDamaged。
7. 叶哈希通过后沿父链逐层重算内部哈希；某一内部节点与记录不一致时，该节点覆盖的整棵子树全部标记为损坏并拒绝读取，兄弟子树不受影响。
8. 单次读取访问的节点数受配置预算约束；超过预算返回 ErrVerificationBudget，不改变缓存与损坏标记，也不计入完成校验次数；非正预算表示不限制。
9. CorruptBlock 与 CorruptNode 是受控的镜像写入入口，只允许在封卷后使用；前者替换块数据并使该块缓存失效，块号越界返回 ErrBlockNotFound，块数据长度不符返回 ErrInvalidRequest；后者替换节点哈希并使该子树缓存失效，节点号越界返回 ErrNodeNotFound，节点哈希为空返回 ErrInvalidRequest；未知卷统一返回 ErrVolumeNotFound。
10. ReplaceRoot 只接受非空且为 64 位十六进制的根哈希；根哈希变化时根代际加一、整卷缓存一次性清空、损坏标记清零并写审计记录；根哈希不变时视为成功且不提升代际。
11. 同一块在同一根代际与同一镜像下的结论固定；损坏标记在根代际内保持，重复读取直接返回 ErrBlockDamaged；快照保留块数据、树、根代际、缓存结论与损坏标记。
12. Restore 校验块数、节点引用与根哈希格式；空载荷、块数据长度不符或树结构不一致返回 ErrBadSnapshot 且现有状态不变；恢复后的校验结论与损坏隔离继续生效；Stats 报告卷数、已封卷数、块数、损坏数、缓存命中数、完成校验数与审计条数。

硬约束：同一块在同一根哈希下的校验结论必须固定（确定性）；根代际替换与缓存清空必须一步生效（并发/原子）；单次读取的校验节点数受预算约束（上限/预算）；损坏标记与根代际必须随快照往返（快照/恢复）。

请交回一次叶块损坏后的隔离结果、一次根哈希替换前后的代际读数，以及单次读取的节点预算计数；不得改动随附检查、跳过或按固定输入写死，只做本地实现且仅依赖标准库。

## 运行方式

```bash
go test ./...
```
