# batch61-go-game-other-03

模块路径：`gsb/batch61-go-game-other-03`
包名：`task`
实现文件：`hud_anchor_arbiter.go`
用例目录：`tests/`

## 题面

HUD 在分辨率切换和元素增删后出现三类异常：两个同优先级元素重叠时，避让顺序随注册次序变化，同一份配置两次布局得到不同坐标；安全区缩小到放不下固定锚点元素时，元素被推出边界而不是折叠；被折叠的元素在空间释放后仍保持折叠，无法恢复显示。玩家看到的界面因此可能越界、重叠或长时间缺块，且同一份配置无法稳定复现。需要在模块 gsb/batch61-go-game-other-03 的文件 hud_anchor_arbiter.go 中实现包名 task、核心类型 HudAnchorArbiter 的 HUD 锚点与避让：安全区设置、元素增删、批量替换、锚点定位、重叠避让、层预算、折叠判定与快照恢复。

公开接口：NewHudAnchorArbiter(cfg HudConfig) *HudAnchorArbiter；Config() HudConfig；SetSafeArea(rect Rect) error；AddElement(elem HudElement) error；RemoveElement(id string) error；ApplyBatch(elems []HudElement) error；Layout() HudLayout；Placement(id string) (Placement, bool)；Elements() []HudElement；Stats() HudStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：1) 安全区宽高必须为正、原点坐标必须非负，否则返回 ErrInvalidRect；设置成功后全部元素重新定位并推进布局版本。2) 未设置安全区就新增元素返回 ErrSafeAreaMissing；元素标识为空、宽高非正、层或优先级为负、锚点未知均返回 ErrInvalidElement；重复标识返回 ErrElementExists。3) 锚点定位：左中右分别贴安全区左缘、水平居中、贴右缘，上中下分别贴顶缘、垂直居中、贴底缘，偏移在对应方向上叠加；中心锚点两轴都居中。4) 元素按层升序、优先级降序、标识升序形成稳定顺序，布局结果按同一顺序输出；同一配置在任意注册顺序下必须得到相同坐标。5) 同层元素矩形相交时，优先级较低者沿垂直方向让位，让位距离记入移位量；优先级较高者保持锚点坐标不变。6) 同优先级元素重叠时按标识升序决定让位次序，不允许依赖注册先后；让位后仍相交或越出安全区的元素不得越界绘制。7) 避让轮次受 MaxAvoidRounds 限制，达到轮次仍相交或让位后离开安全区时元素转为折叠并记录原因，不得裁切或强行推入边界。8) 单层可见元素数受 MaxPerLayer 限制，超出时按优先级从低到高折叠，优先级相同按标识降序；非正上限表示不限制。9) 折叠元素不产生坐标，布局报告可见数与折叠数；折叠状态每次布局重新判定，空间与预算恢复后应重新参与可见集合。10) RemoveElement 对未知标识返回 ErrElementNotFound；删除成功后重新布局并推进版本；AddElement 与 RemoveElement 出错时不得改变现有布局与版本。11) ApplyBatch 先校验整批元素，任一元素非法则整批拒绝且沿用原布局与原版本；全部合法时一次性替换元素集合并只推进一个版本。12) Stats 统计元素、可见、折叠、层数与布局版本；快照必须保留配置、安全区、元素集合与布局版本，恢复后继续布局；Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有布局不变。

硬约束：一批布局变更要么全部生效要么保持原布局与版本（原子）；重叠避让、层预算折叠与元素顺序只由优先级、层和标识决定，同一配置在任意注册顺序下得到相同坐标（确定性/顺序）；单层可见数与避让轮次受上限约束，超限折叠而不是越界（上限/预算）；快照往返必须保留安全区、元素集合与布局版本（快照/恢复）。请交回同优先级重叠元素在两次布局中的坐标、安全区缩到放不下时的折叠标记，以及移除元素后被折叠元素是否回到可见集合的结论。

## 运行方式

```bash
go test ./...
```
