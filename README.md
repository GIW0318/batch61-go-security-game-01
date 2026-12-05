# batch61-go-game-dev-14

模块路径：`gsb/batch61-go-game-dev-14`
包名：`task`
实现文件：`weather_front_scheduler.go`
用例目录：`tests/`

## 题面

锋面进入区域的那几帧里，移动速度和视野修正会突然跳到新天气的数值，旧天气的修正则直接消失；锋面离开后，区域在下一帧就恢复了原状，尾段应有的衰减完全没有出现。同一片区域在相邻两帧里读到的修正列表长度还会变化，渲染端据此算出的移动速度与视野范围无法复现，回放也无法确认哪一帧才是过渡结束。范围是 `gsb/batch61-go-game-dev-14` 的 `weather_front_scheduler.go`，包名 `task`，核心类型 `WeatherFrontScheduler`，负责区域登记、锋面沿路线推进、过渡权重、尾段衰减、修正叠加与状态快照。

公开接口：NewWeatherFrontScheduler(cfg WeatherConfig) *WeatherFrontScheduler；Config() WeatherConfig；AddRegion(regionID string, base WeatherKind) error；StartFront(kind WeatherKind, route []string) error；Advance() (WeatherFrame, error)；Region(regionID string) (RegionWeather, bool)；Front() (FrontState, bool)；Modifier(kind WeatherKind) (WeatherModifier, bool)；Stats() WeatherStats；Reset() error；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 区域编号必须非空且基准天气必须是已定义的五种之一，否则返回 ErrInvalidRegion；重复区域返回 ErrRegionExists；未登记区域返回 ErrRegionNotFound。
2. 修正表固定为：晴朗 1/1、降雨 0.85/0.8、雷暴 0.7/0.6、浓雾 0.9/0.5、炎热 0.8/0.9，两个数值分别是移动与视野系数；未知天气返回 false。
3. 配置必须满足 TransitionFrames、TailFrames、FramesPerRegion、MaxActiveRegions 为正，且 TransitionFrames 不得超过 FramesPerRegion，否则 StartFront 与 Advance 返回 ErrInvalidConfig。
4. StartFront 的路线必须非空、每个区域都已登记且长度不超过 MaxActiveRegions，否则返回 ErrInvalidFront 或 ErrRegionLimit；已有活动锋面时返回 ErrFrontActive。
5. 每次 Advance 推进一帧，锋面按固定帧速前进；Elapsed 从 0 开始，Position 为 Elapsed 除以 FramesPerRegion 后向下取整并封顶在路线末位；锋面到达路线末位后仍要按 TailFrames 继续推进，直到尾段衰减结束才停止活动。
6. 锋面尚未到达的区域保持基准天气权重 1；锋面所在区域在前 TransitionFrames 帧内按已重叠帧数加权，新旧两种修正的权重之和恒为 1。
7. 过渡结束时新天气权重必须正好为 1，旧天气修正移除；过渡结束帧的取整方向不得让权重和偏离 1。
8. 锋面离开区域后，新天气修正在 TailFrames 帧内线性衰减到 0，旧天气权重同步回到 1；衰减完成前不得提前移除新天气修正。
9. 同一区域的新旧天气种类相同时只保留一条修正，权重为 1，不得叠加出两条同类修正；去重只影响修正列表，不改变锋面推进位置。
10. 锋面在区域边界往返时，各区域权重只由当前 Elapsed 与最近一次经过该区域的路线位置决定，不得保留上一次经过的残留权重。
11. 快照必须保留全部区域、基准天气、锋面种类、路线、Elapsed、Position、活动标记与当前帧号；恢复后从原位置继续；空载荷或无法识别的载荷返回 ErrBadSnapshot 且现有状态不变。

硬约束：确定性/帧序（一帧一次推进，权重只由 Elapsed 决定，不随查询顺序变化）；上限/预算（路线长度受 MaxActiveRegions 限制，单区域最多两层权重）；快照/恢复（锋面位置、路线与各区域权重必须随快照往返，恢复后不得从第 0 帧重放）。

请交回过渡中段与过渡结束帧各区域的权重和、锋面离开后尾段最后一帧的修正列表，以及快照恢复后继续推进两帧的位置与权重对照。

## 运行方式

```bash
go test ./...
```
