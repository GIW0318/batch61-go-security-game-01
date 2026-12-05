# batch61-go-game-av-07

模块路径：`gsb/batch61-go-game-av-07`
包名：`task`
实现文件：`chroma_siting_planner.go`
用例目录：`tests/`

## 题面

同一段素材切换到新的色度采样位置后出现三类异常：奇数宽度画面的最后一列色度样本被折回第零列，右缘出现左缘颜色；采样位置落在半像素时，左右两个亮度样本被平均后取整；段边界所在帧的第一行同时套用了新旧两种位置，行内出现半行偏移。逐帧转换结果因此无法复现。需要在模块 gsb/batch61-go-game-av-07 的文件 chroma_siting_planner.go 中实现包名 task、核心类型 ChromaSitingPlanner 的色度采样位置规划：段定义、段查询、逐帧转换、色度样本映射、行计划、整段重建与快照恢复。

公开接口：NewChromaSitingPlanner(cfg SitingConfig) *ChromaSitingPlanner；Config() SitingConfig；DefineSegment(segmentID int, fromFrame, toFrame uint64, siting ChromaSiting) error；SegmentCount() int；SegmentAt(frameID uint64) (SegmentInfo, bool)；ConvertFrame(frameID uint64) (FrameChromaPlan, error)；CachedPlan(frameID uint64) (FrameChromaPlan, bool)；ChromaSample(frameID uint64, cx, cy int) (ChromaMapping, bool)；RowPlan(frameID uint64, cy int) (RowChromaPlan, bool)；RebuildSegment(segmentID int) (int, error)；Stats() SitingStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：1) 段标识必须为正且不重复，重复返回 ErrSegmentExists；起止帧必须从 1 起且起始不大于结束，否则 ErrInvalidRange；水平与垂直相位只允许零或半像素，否则 ErrInvalidSiting。2) 段必须从第 1 帧开始并首尾相接，首个段起始不为 1 返回 ErrSegmentGap，后续段与上一段之间有空缺返回 ErrSegmentGap，重叠返回 ErrSegmentOverlap；段数超过 MaxSegments 返回 ErrSegmentBudget；已有段不得改采样位置。3) 段范围不得超过 MaxFrames；SegmentAt 返回包含该帧的段及帧数，帧不在任何段内返回 false。4) ConvertFrame 只接受已定义段内的帧，未知帧返回 ErrSegmentNotFound，零帧返回 ErrInvalidRequest；转换帧号不得回退，回退返回 ErrFrameOrder。5) 同一帧重复转换必须返回同一份计划，不重复计入已转换帧数；每段第一帧转换时整段建立并标记为已重建，重建次数加一。6) 四二零格式的色度列数为宽度加一后整除二，行数为高度加一后整除二，样本数为两者乘积；四二二格式的色度行数等于画面高度，列数规则相同。7) ChromaSample 只对已转换帧生效，列或行越界返回 false；亮度横坐标由色度列乘二再加水平相位得出，四二零的亮度纵坐标由色度行乘二再加垂直相位得出，四二二的亮度纵坐标等于色度行。8) 半像素相位只把取样位置右移或下移一个亮度样本，不做左右或上下平均；相位为零时取共位样本。9) 当亮度坐标越过画面边界时，坐标取最后一列或最后一行并置复制标记，不得环绕到第零列或第零行；奇数宽高下最后一列或最后一行的色度样本同样按复制处理。10) RowPlan 返回该色度行的样本数、首个与最后一个亮度横坐标及末列复制标记，非法行返回 false；每行内部只使用一种采样位置，不混合新旧段。11) 段切换只在新段第一帧起生效，旧段已缓存的计划保持原段与原采样位置；RebuildSegment 重算指定段内全部缓存帧并返回重算帧数，未知段返回 ErrSegmentNotFound。12) 快照必须保留配置、段表、缓存计划、最后转换帧号与统计；恢复后可继续按段转换，段表与缓存不得丢失；Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有段与缓存不变。Stats 返回段数、已转换帧数、段重建次数、复制样本数与最后转换帧号。

硬约束：同一帧重复转换与同段重复重建必须得到相同计划，不得重复计数（幂等/顺序）；转换帧号与段边界只由输入决定，段内采样位置不随帧漂移（确定性/帧序）；样本数与段数受上限约束，超限失败关闭（上限/预算）；快照往返必须保留段表、缓存计划与最后帧号（快照/恢复）。请交回段切换前后各帧所属段与采样位置、边界列映射的复制标记，以及重复转换同一帧前后的已转换帧计数。

## 运行方式

```bash
go test ./...
```
