# batch61-go-game-render-10

模块路径：`gsb/batch61-go-game-render-10`
包名：`task`
实现文件：`pose_sample_planner.go`
用例目录：`tests/`

## 题面

角色跑步循环在低帧率下出现动作突跳：本地时间越过循环区间后没有保留余量，下一圈起点被整体拖后，脚掌在落地瞬间回弹；事件键在循环端点附近有时触发两次，有时一次都不触发；暂停后骨骼游标被重置，恢复播放时总是从第一根骨骼重新采样，末尾几根骨骼长时间轮不到。美术还发现同一段循环在两台机器上采出的姿态值不同，回放时左右脚交替的节奏对不上。需要在模块 `gsb/batch61-go-game-render-10` 的文件 `pose_sample_planner.go` 中实现包名 `task`、核心类型 `PoseSamplePlanner` 的剪辑时间推进、循环回绕、事件键触发与逐帧骨骼采样。

公开接口：NewPoseSamplePlanner(cfg PosePlanConfig) *PoseSamplePlanner；Config() PosePlanConfig；SetClip(loopStart, loopEnd float64) error；AddTrack(boneID string, mode InterpMode, keys []TrackKey) error；AddEventKey(eventID string, when float64) error；TrackCount() int；Play(speed float64) error；Pause() error；Stop() error；State() PoseState；LocalTime() float64；AdvanceFrame() (PoseFrame, error)；BoneCursor() int；Stats() PoseStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. SetClip 要求起点严格小于终点，否则返回 ErrInvalidClip；停止状态才能推进时间，未播放时 AdvanceFrame 返回 ErrNotPlaying。
2. AddTrack 要求骨骼标识非空、键列表非空且时间严格递增、键时间落在循环区间内；分别返回 ErrInvalidRequest、ErrEmptyTrack、ErrKeyOrder、ErrKeyOutOfRange；重复骨骼返回 ErrBoneExists。
3. 插值模式只接受 Step 与 Linear，其他取值返回 ErrInvalidInterp；Step 取前一个键的值，Linear 在两个键之间按时间比例插值。
4. AddEventKey 要求事件标识非空且时间落在循环区间内，重复标识返回 ErrEventExists；同一时刻允许多个不同标识。
5. Play 的速度不得为负，负值返回 ErrInvalidSpeed；速度为零时推进不改变本地时间、姿态结果与事件计数；从停止状态开始播放时本地时间回到循环起点，从暂停恢复时保留本地时间、骨骼游标与事件触发位置。
6. Pause 只对播放中的剪辑生效并保留本地时间与事件触发位置；Stop 把本地时间、骨骼游标、事件触发位置与帧计数归零并回到停止状态。
7. AdvanceFrame 把逻辑帧长乘速度后推进本地时间；越过循环终点时按循环长度取余并保留余量，结果标记为回绕。
8. 本次推进跨过的事件键按时间升序各触发一次；事件键恰好落在循环终点时本次推进只触发一次，回绕后不重复触发；回绕时先处理越过终点的键，再处理回到起点后的键。
9. 单帧采样的骨骼数受 BonesPerFrame 限制；轨道数多于预算时只采当前游标窗口内的骨骼，游标按预算推进，下一帧从上次停下的位置继续。
10. 采样结果按骨骼标识稳定排序，姿态值只由本地时间与轨道键决定；Stats 返回帧数、回绕数、事件数、采样数、轨道数与事件键数。
11. 快照必须保留循环区间、轨道与键、事件键、播放状态、本地时间、速度、骨骼游标、帧计数与统计；恢复后继续推进，非法快照返回 ErrBadSnapshot 且现有播放状态不变。

硬约束：本地时间推进与回绕必须确定，同一输入序列在任何机器上得到相同的时间与姿态；单帧骨骼预算必须按游标轮转，长时间运行不得让尾部骨骼长时间得不到采样；暂停、停止、恢复与快照必须原子生效，事件计数不能重复也不能遗漏。

请交回跨循环端点的事件触发记录、暂停恢复前后的本地时间对照，以及骨骼预算轮转两帧的采样序列。

## 运行方式

```bash
go test ./...
```
