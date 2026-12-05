# batch61-go-safety-other-03

模块路径：`gsb/batch61-go-safety-other-03`
包名：`task`
实现文件：`redaction_residue_verifier.go`
用例目录：`tests/`

## 题面

脱敏发布后的文档仍能被检索到原始文字：可见层已经替换，隐藏层与文档元数据还保留着同一段文字；增量修订里被删除的段落仍可恢复；发布与代际切换分两步执行，校验失败时文档已经切到新代际。更严重的是两次脱敏之间的校验结论没有保留，上一代内容无法回退。模块 gsb/batch61-go-safety-other-03 的文件 redaction_residue_verifier.go 需要实现包名 task、核心类型 RedactionResidueVerifier，负责文档代际、脱敏文本登记、跨层残留校验、回退与发布。

公开接口：NewRedactionResidueVerifier(cfg VerifierConfig) *RedactionResidueVerifier；Config() VerifierConfig；CreateDocument(docID string, content DocumentContent) error；Redact(docID string, req RedactRequest) (Generation, error)；Verify(docID string) (VerificationResult, error)；Publish(docID string) (Generation, error)；Document(docID string) (DocumentState, bool)；Generation(docID string, number int) (Generation, bool)；Findings(docID string) ([]ResidueFinding, bool)；Stats() VerifierStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 文档标识不能为空；重复文档返回 ErrDocumentExists；文档数量达到 MaxDocuments 返回 ErrDocumentLimit；新文档代际为一，状态为草稿；各项非正上限不限制。
2. 脱敏请求必须给出新一代内容与非空文本列表；文本不能为空白；同一请求内出现重复文本返回 ErrInvalidRequest；累计脱敏文本数达到 MaxSensitiveTexts 返回 ErrSensitiveLimit。
3. 脱敏的基线代际必须等于当前代际，否则返回 ErrStaleGeneration；文档已发布时返回 ErrDocumentPublished；每次脱敏分配新的代际编号，即使上一代因残留被回退，编号也不复用，新代际编号超过 MaxGenerationsPerDoc 返回 ErrGenerationLimit；新的脱敏同时清除上一次残留结论。
4. 每次脱敏都把本次文本并入文档的脱敏文本集合，后续校验必须同时覆盖此前所有脱敏文本，不能只检查本次。
5. 校验只对已脱敏代际执行；草稿、已回退或已发布状态返回 ErrNotRedacted。
6. 残留检查覆盖可见层、隐藏层、元数据值、增量修订文本（包括已删除修订）、图像文字层，以及同形字替换后的规范化文本；任一位置匹配任一脱敏文本即判定失败。
7. 失败时记录每个残留位置与脱敏文本摘要，位置按层命名：可见层与隐藏层用层名加序号，元数据用键名，修订用修订标识，图像文字用层名加序号；结论按层与位置稳定排序；失败代际保留为已拒绝，不产出任何发布结果。
8. 失败即回退到上一代，文档当前代际与状态回到回退状态；回退后不能直接校验或发布，必须先重新脱敏。
9. 全部层通过时状态变为已校验，校验计数增加；失败时失败计数增加，并保留最后一次残留结论供查询；统计返回文档、代际、校验、失败与发布计数。
10. 发布只允许已校验代际；草稿、已脱敏或已回退状态返回 ErrNotVerified；重复发布返回 ErrAlreadyPublished；发布与代际切换必须同一步完成。
11. 快照保留文档、全部代际与状态、脱敏文本集合、残留结论与计数；文档视图返回当前代际、状态、脱敏文本数与残留结论数；恢复后已发布文档不能再次发布，已回退文档不能直接校验。
12. 恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变。

硬约束：发布与代际切换同一步完成，失败不得留下部分发布结果（并发/原子）；并发脱敏只有基线等于当前代际的一次成功，其余返回 ErrStaleGeneration（并发/原子）；代际、脱敏文本集合、残留结论与计数必须随快照往返，恢复后各状态判定不变（快照/恢复）；文档数、代际数与脱敏文本数封顶，超限失败关闭（上限/预算）；同一内容与同一脱敏文本集合得到相同校验结论与相同排序的残留位置（确定性）。

请交回隐藏层残留、元数据残留与回退后重新脱敏三种情形下的校验结论，以及发布前后的代际编号。

## 运行方式

```bash
go test ./...
```
