# batch61-go-game-other-01

模块路径：`gsb/batch61-go-game-other-01`
包名：`task`
实现文件：`gamepad_device_arbiter.go`
用例目录：`tests/`

## 题面

本地对局同时接入两只手柄后出现三类异常：同一逻辑帧接入的两只手柄被随意分到席位，再运行时席位顺序又变了；一只手柄断连后席位仍保留，新手柄却在保留期内抢到同一席位，原手柄回来时无处落座；全部手柄断连进入暂停，重新接回后对局进度被清零。席位归属和暂停状态因此无法复现。需要在模块 gsb/batch61-go-game-other-01 的文件 gamepad_device_arbiter.go 中实现包名 task、核心类型 GamepadDeviceArbiter 的本地手柄与席位仲裁：逻辑帧推进、手柄接入、席位指派、自动指派、断连保留、重新接回、暂停判定与快照恢复。

公开接口：NewGamepadDeviceArbiter(cfg PadConfig) *GamepadDeviceArbiter；Config() PadConfig；SetFrame(frame uint64) error；Frame() uint64；StartMatch() MatchStatus；Attach(deviceID string) (PadDevice, error)；AssignSeat(deviceID string, seat int) error；AutoAssign() ([]SeatAssignment, error)；Detach(deviceID string) (PadDevice, error)；Reattach(deviceID string) (PadDevice, error)；SeatInfo(seat int) (SeatInfo, bool)；Device(deviceID string) (PadDevice, bool)；Match() MatchStatus；Stats() PadStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：1) SetFrame 只允许前进或停留在同一帧，回退返回 ErrFrameOrder；接入、断连、保留到期与席位释放只在逻辑帧边界生效，不读系统时钟。2) 席位总数与待接入上限必须为正，保留帧数不得为负，否则返回 ErrInvalidConfig；席位编号从零到总数减一。3) Attach 要求设备标识非空，否则 ErrInvalidRequest；新设备在当前帧记为已接入且不带席位，重复接入返回原记录；仍在保留期的设备必须走重新接回，直接接入返回 ErrDeviceHeld。4) 未指派席位的手柄数受 MaxPending 限制，超限接入返回 ErrPendingBudget 且不留下记录。5) AssignSeat 只接受已接入且未断连的设备，否则 ErrNotAttached；席位号越界返回 ErrSeatOutOfRange；同一席位重复指派给同一设备视为成功，改派其他席位返回 ErrAlreadySeated。6) 已被活动设备占用的席位返回 ErrSeatTaken，仍处于保留期的席位返回 ErrSeatHeld；指派要么同时写入设备与席位表，要么都不生效。7) AutoAssign 按设备标识升序处理全部已接入未指派设备，依次占用编号最小的空闲席位；同一帧接入的多只手柄按该顺序稳定落座，结果按席位升序返回。8) 空闲席位不足时 AutoAssign 不指派任何设备并返回 ErrSeatTaken；已指派设备与保留期席位不参与本次挑选。9) 已指派设备断连后席位保留固定帧数，设备转为保留状态并记录保留截止帧；保留期内席位只能由原设备重新接回，其他设备请求返回 ErrSeatHeld。10) 逻辑帧越过保留截止帧后席位自动释放，设备转为已释放；未越过截止帧不得提前释放。11) 重新接回只对仍在保留期的原设备生效，成功后回到原席位并清除保留；保留已过期或设备不在保留状态返回 ErrNotHeld，未知设备返回 ErrDeviceNotFound。12) 全部本地手柄断连或释放后对局进入暂停，活动设备数为零而保留席位仍计数；重新接回后暂停解除且对局进度不得重置；StartMatch 推进对局代际而不清空席位，Match 返回帧号、暂停、活动数、保留数与代际，Stats 与快照必须保留配置、帧号、设备、席位、保留截止帧、暂停状态与对局代际，Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot。Stats 统计设备、活动、保留、已释放、席位总数、暂停与帧号。

硬约束：同一席位的指派与设备记录必须同时成功或同时不生效（原子）；接入、断连、保留到期只按注入的逻辑帧推进，同一输入顺序得到相同席位归属（帧序/确定性）；待接入数与保留帧数受上限约束，超限失败关闭（上限/预算）；快照往返必须保留保留截止帧、席位与暂停状态（快照/恢复）。请交回同一帧接入两只手柄后的席位序列、断连保留期内席位归属与保留截止帧，以及全部断连后重新接回时的暂停标记。

## 运行方式

```bash
go test ./...
```
