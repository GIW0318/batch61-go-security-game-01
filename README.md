# batch61-go-game-dev-18

模块路径：`gsb/batch61-go-game-dev-18`
包名：`task`
实现文件：`lobby_ready_coordinator.go`
用例目录：`tests/`

## 题面

房间倒计时在最后一人取消准备后仍继续走完并开了对局；房主离开后房间没有新房主，已确认的准备状态被清空；倒计时结束帧与下一帧之间又重复启动了一次。需要在模块 `gsb/batch61-go-game-dev-18` 的文件 `lobby_ready_coordinator.go` 中实现包名 `task`、核心类型 `LobbyReadyCoordinator` 的准备协调：创建房间、入座与离座、按席位记录准备、推进逻辑帧并冻结或完成倒计时。

公开接口：NewLobbyReadyCoordinator(cfg LobbyConfig) *LobbyReadyCoordinator；Config() LobbyConfig；CreateRoom(roomID string) error；Join(roomID, playerID string) (Seat, error)；Leave(roomID, playerID string) error；SetReady(roomID, playerID string, ready bool, requestID string, frame int64) error；Room(roomID string) (RoomState, error)；Seats(roomID string) ([]Seat, error)；Host(roomID string) (string, error)；AdvanceRoom(roomID string, frame int64) (RoomState, error)；Stats() LobbyStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 房间标识非空且不得重复；重复创建返回 ErrRoomExists，未知房间统一返回 ErrRoomUnknown。
2. 玩家标识非空，同一玩家不能同时在两个房间入座；重复加入同一房间返回 ErrPlayerSeated，已在别的房间返回 ErrPlayerBusy。
3. 席位序号从 0 开始并按最小空闲序号分配，序号小者优先；首个入座玩家成为房主，席位数不得超过 MaxSeats，超出返回 ErrRoomFull。
4. 离座必须按玩家标识找到席位，未入座返回 ErrPlayerNotSeated；房主离开后由当前最小席位的玩家接任，迁移次数记录在统计里。
5. 准备请求号必须非空，逻辑帧不得小于房间当前帧，否则返回 ErrFrameOrder；已开始房间拒绝准备变更并返回 ErrRoomStarted。
6. 同一请求号重复提交只结算一次；不同请求号但目标状态与当前一致时视为成功，不重复计数。
7. 同一帧内实际发生的准备变更数受 MaxReadyChangesPerFrame 限制，超出返回 ErrFrameBudget 且该次变更不生效。
8. 房间状态固定取 waiting、countdown、started 三个值；全部席位准备好且席位数达到 MinSeats 时进入倒计时，结束帧为当前帧加 CountdownFrames，未达到最少席位数时保持等待。
9. 倒计时期间任一玩家取消准备立即回到等待并清空结束帧；取消发生在倒计时结束帧也必须冻结并回到等待，不得开始对局。
10. AdvanceRoom 到达结束帧时只启动一次，记录当时的席位快照；启动后的准备变更返回 ErrRoomStarted，加入也返回 ErrRoomStarted，席位快照不得被后续帧改写。
11. 房主迁移只改变房主标识与迁移计数，其余席位的准备标记保持不变；离开玩家的准备标记随席位一起移除。全部席位已准备与房主离开同帧到达时，先处理离座，再按剩余席位重新裁决是否启动。
12. 快照必须保留构造配置、房间、席位、准备标记、倒计时结束帧、启动快照与请求记录；恢复后不得重新开始已启动房间，也不得把倒计时回退到更早帧。

硬约束：开始对局、席位快照与状态迁移必须在同一次操作中完成；同一房间的并发准备请求只能结算一次，最终准备集合必须确定；席位上限与单帧准备变更数都受配置约束，达到边界必须失败关闭；席位顺序、帧序与启动帧必须完全确定。

请交回取消准备前后的倒计时结束帧、房主迁移前后的准备集合，以及恢复快照后启动对局的席位快照。

## 运行方式

```bash
go test ./...
```
