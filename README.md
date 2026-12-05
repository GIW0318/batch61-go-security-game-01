# batch61-go-game-render-03

模块路径：`gsb/batch61-go-game-render-03`
包名：`task`
实现文件：`particle_emission_scheduler.go`
用例目录：`tests/`

## 题面

粒子发射器用整数分子与分母描述每帧速率，连续推进后实际生成数量比预期少；暂停再恢复时不足一枚的余量被清零；存活数到达上限时，已经生成的粒子被整批回滚，爆发申请也没有留下丢弃记录。需要在模块 gsb/batch61-go-game-render-03 的 particle_emission_scheduler.go 中实现包名 task、核心类型 ParticleEmissionScheduler 的粒子生成裁决：按帧结转速率余量，在指定帧处理爆发申请，并用存活上限约束生成。

公开接口：NewParticleEmissionScheduler(cfg EmissionConfig) *ParticleEmissionScheduler；Config() EmissionConfig；AddEmitter(spec EmitterSpec) error；RemoveEmitter(id string) error；Pause(id string) error；Resume(id string) error；ScheduleBurst(id string, frame uint64, count int) error；AdvanceFrame() ([]Particle, error)；LiveParticles() []Particle；Release(particleID uint64) error；PendingNumerator(id string) (int, error)；Stats() EmissionStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 发射器标识必须非空，速率分子不得为负，分母必须为正；存活上限非正时添加发射器返回配置错误；重复标识返回已存在错误，未登记标识上的暂停、恢复、爆发与余量查询返回未知发射器错误。
2. 每帧速率生成数等于当前结转分子加分子后除以分母取整，余数结转到下一帧；余量在暂停期间保留，恢复后继续参与计算。
3. 暂停期间的帧不生成粒子，也不推进余量；暂停期间到期的爆发不生成，恢复后也不补发；重复暂停或重复恢复视为成功，不改变状态。
4. 爆发申请必须指向尚未到达的帧且数量为正，否则返回爆发错误；爆发只在指定帧生效，提前的帧不受影响。
5. 爆发与速率在同一帧同时生效，速率生成在前、爆发生成在后；速率为零的发射器收到爆发申请时仍按爆发数量申请存活名额。
6. 同一帧存在多个发射器时，按发射器标识升序处理，每个发射器内部按申请先后生成；粒子编号按实际生成顺序连续递增。
7. 存活数达到上限后，新的申请不得生成粒子，未生成的申请计入丢弃且不回滚本帧已经生成的粒子；名额只剩少量时，爆发申请按到达序取舍，余下申请同样计入丢弃。
8. 移除发射器会清空其存活粒子并释放名额；按粒子编号释放单个存活粒子，未知编号返回粒子错误。
9. 快照必须保留帧号、存活粒子、累计生成与丢弃、各发射器余量、暂停状态与未到期爆发；恢复后从原帧继续；空载荷或不可识别的载荷返回快照错误且现有内容不变。
10. 推进一帧必须一次性完成本帧全部发射器的生成与丢弃统计，读取方不得看到半帧数据；相同操作序列必须得到相同的粒子编号与生成顺序。
11. 统计需给出当前帧、发射器数量、存活数量、累计生成、累计丢弃与暂停数量；移除发射器后统计同步减少。

硬约束：帧号严格递增且同帧生成顺序确定（确定性/帧序）；存活上限是硬上限，超出必须丢弃且不回滚（上限/预算）；余量与暂停状态、存活表必须随快照往返（快照/恢复）；同一帧的生成与丢弃统计必须原子提交（并发/原子）。

请交回余量跨帧结转两帧后的生成数量、暂停恢复前后余量的变化，以及存活上限耗尽时本帧生成与丢弃的计数。

## 运行方式

```bash
go test ./...
```
