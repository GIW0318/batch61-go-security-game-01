# batch61-go-game-av-01

模块路径：`gsb/batch61-go-game-av-01`
包名：`task`
实现文件：`hdr_metadata_segmenter.go`
用例目录：`tests/`

## 题面

HDR 母版交付链路里，同一段画面在播放端被读成了两套亮度声明：段首声明的峰值是 1000 尼特，段中却有帧按 600 尼特处理；关键帧处本应切换的动态值没有生效，非关键帧上临时写入的值反而被当成了当前值。更麻烦的是，首个片段缺少静态母版声明时，查询接口擅自填入了默认母版值，导致下游无法区分“没有声明”和“声明为零”。需要在模块 gsb/batch61-go-game-av-01 的文件 hdr_metadata_segmenter.go 中实现包名 task、核心类型 HdrMetadataSegmenter 的元数据分段器：静态母版登记、逐帧声明接收、段表维护、帧查询、峰值超限记录、统计与快照恢复。

公开接口：NewHdrMetadataSegmenter(cfg SegmentConfig) *HdrMetadataSegmenter；Config() SegmentConfig；AppendFrame(decl FrameDecl) (FrameView, error)；QueryFrame(frame int) (FrameView, bool)；Segments() []MetadataSegment；Stats() SegmentStats；LastStatic() (StaticMastering, bool)；PendingDynamic() (int, bool)；Snapshot() ([]byte, error)；Restore(data []byte) error。

行为与边界：
1. 帧号必须从 0 开始连续递增，跳号、回退或重复提交同一帧都返回 ErrFrameOrder，且不改变已有段与统计。
2. 静态母版声明只在首帧或关键帧上生效；非首帧且非关键帧携带静态声明返回 ErrStaticSealed；代号必须为正、峰值必须为正、最小亮度不得大于峰值，否则返回 ErrInvalidRequest。
3. 同一代号重复登记返回 ErrStaticExists；新代号登记成功后成为后续段的已登记静态值。
4. 帧 0 总是开启第一段；关键帧上出现与当前不同的动态值、或携带新的静态声明时开启新段；非关键帧不开启新段。
5. 新段开启时上一段立即封口，封口段的结束帧、静态代号与动态值不再变化，后续帧不得回填或重开。
6. 非关键帧上写出的动态值只作为待生效值保存，当前帧仍沿用段首动态值，最近一次待生效值覆盖更早的值。
7. 关键帧上的动态值与当前值相同则不开启新段，待生效值清空；不同则新段采用该值。
8. 未携带静态声明的新段按回退段处理，只引用最近一次已登记的静态值；从未登记过静态值时，查询返回回退标记与零值，不得填入默认母版值。
9. 帧峰值严格大于所在段声明的峰值时标记超限并记录帧号；等于或小于声明峰值都不算超限，峰值本身不改写画面值。
10. 段数受 MaxSegments 限制，超限返回 ErrSegmentBudget 且当前帧、待生效值与统计都不变；MaxOverPeak 限制超限帧号记录条数，记录满后仍标记超限但不再追加记录。
11. 快照必须包含全部段、已登记静态值、当前动态值、待生效值与下一帧号；恢复后段号与超限记录继续有效，查询结果必须与快照前一致。
12. Restore 不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一帧号只能被一个提交成功写入，并发提交必须保持段表与统计一致（并发/原子）；段号、封口状态、静态代号与待生效值必须随快照往返，恢复后不得重新打开已封口段或退回旧代号（快照/恢复）；段数与超限记录都设有上限，达到上限必须失败关闭（上限/预算）；段表只由帧号与关键帧位置决定，相同输入无论提交先后都必须得到相同段划分（确定性/帧序）。

请交回首帧缺省声明与正常声明两种情况下 QueryFrame 的回退标记差异、关键帧切换前后的段号变化，以及峰值超过声明值时被记录的帧号清单。

## 运行方式

```bash
go test ./...
```
