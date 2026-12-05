# batch61-go-game-render-04

模块路径：`gsb/batch61-go-game-render-04`
包名：`task`
实现文件：`meshlet_cone_culler.go`
用例目录：`tests/`

## 题面

背面朝向视点的网格簇仍被提交，画面出现内部穿插；视锥边缘的簇整批消失；每帧可见名额不足时，被挤出的簇被记成不可见，下一帧也没有重新判定。需要在模块 gsb/batch61-go-game-render-04 的 meshlet_cone_culler.go 中实现包名 task、核心类型 MeshletConeCuller 的网格簇剔除：先用包围球与法线锥做背面判定，再做视锥粗判，通过者按优先级与标识填入每帧可见名额。

公开接口：NewMeshletConeCuller(cfg CullConfig) *MeshletConeCuller；Config() CullConfig；AddMeshlet(spec MeshletSpec) error；RemoveMeshlet(id string) error；SetCamera(eye Vec3i, planes []Plane) error；SetFrame(frame uint64) error；Evaluate() (CullResult, error)；Result() (CullResult, bool)；StatusOf(id string) (CullStatus, bool)；VisibleIDs() []string；Stats() CullerStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 网格簇标识必须非空，包围球半径不得为负，法线锥轴不得为零向量，锥余弦阈值必须在 0 到 1000 之间；重复标识返回已存在错误。
2. 移除不存在的网格簇返回未知网格簇错误；已判定过的同一帧内不得再增删网格簇或更换相机，必须等帧号推进。
3. 帧号必须严格递增；同一帧重复查询必须返回同一份判定结果，帧号推进后才允许重新判定。
4. 相机必须至少包含一个平面，平面法向量不得为零向量，否则返回相机错误；未设置相机时判定返回缺少相机错误。
5. 背面判定只看法线锥：视线方向为视点减包围球心，视线与锥轴夹角小于等于锥半角才算通过，夹角严格大于锥半角即剔除；视线长度不改变夹角结论，只比较方向。
6. 视锥判定采用保守口径：只要存在一个平面使球心到平面的有符号距离加半径小于零才剔除；等于零表示相触，仍按可见处理。
7. 通过两项判定的簇按优先级从高到低、同优先级按标识升序填入可见名额；名额为非正数表示不限制。
8. 名额耗尽后的簇记为名额外，不得记为不可见；名额外簇在下一帧必须重新参与判定，不得沿用上一帧结论。
9. 结果需分别给出可见、不可见与名额外集合，三个集合互斥且并集等于已登记簇；状态查询对未判定簇返回未判定。
10. 快照必须保留网格簇定义、相机、帧号与最近一次判定结果；恢复后同一帧重复查询仍返回同一结果；空载荷或不可识别的载荷返回快照错误且现有内容不变。
11. 统计需给出已登记簇数、可见数、不可见数、名额外数与当前帧；判定前可见与不可见为零。

硬约束：同一帧的判定必须幂等，重复查询与并发读取只能看到完整结果（确定性/帧序、幂等/顺序）；可见名额是硬上限，超出者进入名额外而不是丢弃（上限/预算）；网格簇、相机与判定结果必须随快照往返（快照/恢复）。

请交回背面判定与视锥判定各自剔除的簇、名额不足时可见与名额外的分界，以及同帧重复判定结果是否逐字段一致。

## 运行方式

```bash
go test ./...
```
