# batch61-go-game-render-07

模块路径：`gsb/batch61-go-game-render-07`
包名：`task`
实现文件：`screen_reflection_marcher.go`
用例目录：`tests/`

## 题面

屏幕空间反射在水面与湿地砖上出现异常：同一像素的反射时有时无，射线在几何后方很深的位置仍被判成命中，画面出现一条锐利的亮边；镜头贴近画面边缘时，部分射线会把整帧的步进额度耗尽，后续反射全部退回环境反射。更麻烦的是，同一请求在重放时被反复结算，帧内已用步数不断累加，导致同一段回放两次得到不同的反射结果。深度缓冲里未写入的像素有时被当成零深度，射线在完全空的背景上被立刻拦截；相邻像素的厚度判定也没有统一口径，同一几何在不同步数下给出相反的结论。画面边缘的淡出强度同样忽强忽弱，靠近边框的反射会突然整块消失。需要在模块 `gsb/batch61-go-game-render-07` 的文件 `screen_reflection_marcher.go` 中实现包名 `task`、核心类型 `ScreenReflectionMarcher` 的屏幕空间反射步进：在深度缓冲上按固定步数前进，按几何厚度裁决命中，并按屏幕边缘距离淡出。

公开接口：NewScreenReflectionMarcher(cfg ReflectionConfig) *ScreenReflectionMarcher；Config() ReflectionConfig；BeginFrame(frameID uint64) error；EndFrame() error；Resize(width, height int) error；SetDepth(x, y int, depth float64) error；DepthAt(x, y int) (float64, bool)；Trace(req ReflectionRequest) (ReflectionHit, error)；Result(id uint64) (ReflectionHit, bool)；Stats() ReflectionStats；ClearDepth()；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 帧必须由 BeginFrame 打开，帧号严格递增；重复打开返回 ErrFrameOpen，回退返回 ErrFrameOutOfOrder；未开帧调用 Trace 返回 ErrNoFrame，无帧时 EndFrame 返回 ErrNoFrame。
2. 深度缓冲按行列寻址，SetDepth 越界返回 ErrOutOfBounds，深度超出 NearDepth 到 FarDepth 返回 ErrDepthOutOfRange；未写入的像素按 FarDepth 返回。
3. Resize 只接受正宽高，重建后全部像素回到 FarDepth，非法尺寸返回 ErrInvalidSize。
4. Trace 的请求编号必须非零，方向向量不得为零；否则返回 ErrInvalidRequest。
5. 射线从起点按固定步长与深度增量推进，位置向下取整落到样本；位置恰好落在样本边界时归入后一个样本；每步比较射线深度与样本深度，射线深度严格大于样本深度且厚度不超过 ThicknessLimit 才判命中。
6. 命中结果带屏幕边缘淡出系数；像素到最近屏幕边的距离达到 EdgeFadePixels 时系数为一，越靠近边缘系数越小。
7. 步数达到 MaxSteps 仍未命中时判未命中并标记回退环境反射，Steps 记录实际消耗的步数；射线在预算耗尽前离开屏幕时同样判未命中并标记回退，剩余步数不再消耗。
8. 每帧步进额度受 StepBudgetPerFrame 限制；一次追踪所需步数超过剩余额度时返回 ErrStepBudget，不消耗任何步数，也不登记该请求。
9. 同一请求编号只结算一次；重复提交同一编号直接返回首次结果，不重新步进、不再占用额度。
10. Stats 返回请求数、命中数、未命中数、已用步数与回退数；Result 按编号返回已结算结果。
11. 快照必须保留深度缓冲、帧号、每帧已用步数、统计与已结算结果；恢复后帧号继续递增，非法快照返回 ErrBadSnapshot 且现有缓冲与结果不变。

硬约束：步进预算与每帧额度必须失败关闭；同一编号的结算必须幂等，重复提交不得改变步数与统计；同一深度缓冲与同一请求序列在任意机器上必须得到完全一致的命中位置与淡出系数。

请交回边缘淡出的系数记录、同一编号重复提交前后的步数对照，以及额度耗尽被拒绝的请求清单。

## 运行方式

```bash
go test ./...
```
