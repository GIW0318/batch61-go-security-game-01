# batch61-go-game-render-08

模块路径：`gsb/batch61-go-game-render-08`
包名：`task`
实现文件：`shadow_volume_caster.go`
用例目录：`tests/`

## 题面

角色走进狭窄走廊时，方向光阴影体突然整块消失，墙面上出现锯齿状的漏光；同一盏灯在相邻两帧里挤出的顶点数不断变化，内存占用忽高忽低；更奇怪的是，上一帧因超出顶点预算而被放弃一部分的阴影体，在下一帧仍被继续沿用，漏光迟迟不恢复。美术还发现轮廓边方向与光照方向接近平行时，阴影体上会多出一片零面积的四边形，深度测试结果随之错乱。需要在模块 `gsb/batch61-go-game-render-08` 的文件 `shadow_volume_caster.go` 中实现包名 `task`、核心类型 `ShadowVolumeCaster` 的轮廓边提取与阴影体挤出。

公开接口：NewShadowVolumeCaster(cfg ShadowConfig) *ShadowVolumeCaster；Config() ShadowConfig；BeginFrame(frameID uint64) error；SetMesh(vertices []Vec3, triangles [][3]int) error；AddLight(lightID string, dir Vec3) error；SetLightDirection(lightID string, dir Vec3) error；RemoveLight(lightID string) error；Prepare(lightID string) (ShadowSilhouette, error)；Extrude(lightID string) (ShadowVolume, error)；BuildVolume(lightID string) (ShadowVolume, error)；Volume(lightID string) (ShadowVolume, bool)；InvalidateVolumes()；Stats() ShadowStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 阴影体按逻辑帧构建，BeginFrame 的帧号必须严格递增，回退返回 ErrFrameOutOfOrder；开始新帧不清空已构建的完整阴影体。
2. SetMesh 要求顶点数至少三个，三角形索引必须在范围内且互不相同；越界返回 ErrInvalidTriangle，重复索引返回 ErrDegenerateTriangle，顶点不足返回 ErrInvalidMesh。
3. 光源标识非空，方向向量不得为零；重复光源返回 ErrLightExists，未知光源返回 ErrLightNotFound，空方向返回 ErrInvalidDirection。
4. Prepare 需要网格与光源都已登记，否则返回 ErrNoMesh 或 ErrLightNotFound；它按共享边两侧三角形的朝向提取轮廓边，三角形法线与光源方向点积小于零视为朝向光源、大于零视为背向光源，只保留一侧朝向光源、另一侧背向光源的边。
5. 轮廓边按端点编号升序排列；边界边（只有一个相邻三角形）不参与轮廓；与光源方向平行的轮廓边跳过并计入退化边数，不生成零面积四边形。
6. Extrude 必须在同一光源已 Prepare 后调用，否则返回 ErrNotPrepared；每条轮廓边生成一个四边形，包含两个原始顶点与两个沿光源方向挤出的顶点。
7. 每个光源可挤出的顶点总数受 MaxVerticesPerLight 限制；按排序后的边依次加入，放不下整条边的四个顶点时放弃该边并计入超出边数，体积标记为不完整。
8. 完整阴影体在同一网格版本与同一光源方向下可跨帧复用；被标记为不完整的体积不得跨帧复用，下一帧必须重新提取轮廓边；网格重建或光源方向变化会让该光源的阴影体失效，查询返回 false。
9. InvalidateVolumes 清空全部已构建体积与轮廓集合，但不改动网格与光源登记，之后重新构建。
10. Volume 返回该光源最近一次构建的体积；Stats 返回光源数、网格顶点数、三角形数、轮廓边数、退化边数、不完整体积数与累计构建次数。
11. 快照必须保留网格与版本、光源方向与版本、帧号、轮廓边、已构建体积与统计；恢复后帧号继续递增，非法快照返回 ErrBadSnapshot 且现有网格、光源与体积不变。

硬约束：顶点预算必须失败关闭，超出的边只能整条放弃并留下不完整标记；同一网格与同一光源方向的轮廓边顺序、挤出顺序必须确定，任何机器上得到相同顶点序列；网格重建、光源方向变化与快照恢复必须原子生效，不能留下半旧半新的体积。

请交回轮廓边的定序清单、顶点预算超出时被放弃的边，以及光源方向变化前后的体积复用结论。

## 运行方式

```bash
go test ./...
```
