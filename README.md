# batch61-go-safety-auth-19

模块路径：`gsb/batch61-go-safety-auth-19`
包名：`task`
实现文件：`credential_exchange_broker.go`
用例目录：`tests/`

## 题面

在凭据管理器之间迁移通行密钥时，导出没有逐条确认就整包封装；导入把同一凭据标识在不同依赖方下的记录当成重复丢掉；中途有一条记录冲突，已经写入的记录却留在目标端，源端也被提前撤销。这些现象让迁移既无法回退，也无法确认凭据归属。需要在模块 `gsb/batch61-go-safety-auth-19` 的文件 `credential_exchange_broker.go` 中实现包名 `task`、核心类型 `CredentialExchangeBroker` 的凭据迁移：逐条确认、封装、按依赖方去重导入、整包回退与源端撤销。

公开接口：NewCredentialExchangeBroker(cfg ExchangeConfig) *CredentialExchangeBroker；Config() ExchangeConfig；SetNow(now time.Time)；RegisterManager(managerID string) error；AddCredential(managerID string, rec CredentialRecord) error；BeginExport(sourceID, targetID string) (ExchangePackage, error)；ConfirmExport(exchangeID, credentialID, relyingParty string) error；SealExchange(exchangeID string) error；Import(exchangeID, targetID string) (ImportResult, error)；RevokeSource(exchangeID string) error；LookupCredential(managerID, relyingParty, credentialID string) (CredentialRecord, bool)；InspectPackage(exchangeID string) (ExchangePackage, bool)；Stats() ExchangeStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 管理器标识必须非空；重复登记返回 ErrManagerExists；凭据记录要求依赖方、凭据标识与材料标识非空，重复键返回 ErrCredentialExists。
2. 每个管理器保存的凭据数受 MaxCredentialsPerManager 限制，超限返回 ErrCredentialBudget；不可备份与已撤销的凭据都不进入导出。
3. BeginExport 要求源端与目标端都存在且不同；源端没有可导出的凭据返回 ErrNothingToExport；导出包按依赖方与凭据标识排序，标识由单调计数器生成。
4. ConfirmExport 只对未封装的导出包生效；逐条标记确认，重复确认同一项视为成功；未知导出包或未知项返回错误。
5. SealExchange 要求所有项都已确认，否则返回 ErrExportIncomplete；封装后导出包不可再修改，重复封装返回 ErrExchangeUsed。
6. Import 只接受已封装的导出包；调用方目标必须与封装时绑定的目标一致，否则返回 ErrIdentityMismatch；同一导出包只能导入一次。
7. 导入按依赖方与凭据标识组成的键去重：目标端已有完全相同的记录时跳过，不产生第二份，也不覆盖原记录。
8. 同一键但材料标识不同的记录视为冲突，返回 ErrCredentialConflict，整包回退：目标端不得留下任何本次新增记录，源端保持可用；导入保留源端记录的备份资格，不得在目标端扩大。
9. 导入新增数量受目标端上限限制，超限同样整包回退；ImportResult 返回新增数与跳过数。
10. RevokeSource 只在导入成功后生效，把本次导出的源端凭据标记为已撤销；未知或未导入的导出包返回错误。
11. 源端存在受本地策略保护的凭据时，撤销不能完成，导出包标记为待撤回并返回保护错误；待撤回的导出包不得再次导入。
12. 快照保留管理器、凭据、导出包、确认项、封装与导入标记、待撤回标记以及计数器；恢复后已导入的导出包不得重新导入；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变。

硬约束：导入必须整包原子提交，任一条冲突或超限都回退到导入前状态（并发/原子）；导出包只能导入一次，重复导入与重复封装必须被拒绝（幂等/顺序）；去重键由依赖方与凭据标识共同决定，同一凭据标识跨依赖方不算重复（确定性）；快照往返保留封装、导入与待撤回标记，恢复后不得重放已导入的包（快照/恢复）。

请交回逐条确认到封装的完整路径、冲突导入后的目标端与源端状态，以及已导入导出包再次导入时的结论。

## 运行方式

```bash
go test ./...
```
