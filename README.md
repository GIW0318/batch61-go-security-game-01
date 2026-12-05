# batch61-go-safety-net-05

模块路径：`gsb/batch61-go-safety-net-05`
包名：`task`
实现文件：`macsec_key_agreement.go`
用例目录：`tests/`

## 题面

链路层组密钥的成员认证与分发在密钥服务器离线后出现两个参与者同时分发会话密钥；旧代际密钥在重叠期结束后仍能通过校验；序号窗口之外的报文被重复接受。范围是 `gsb/batch61-go-safety-net-05` 的 `macsec_key_agreement.go`，包名 `task`，核心类型 `MacsecKeyAgreement`，负责参与者集合、密钥服务器选举、会话密钥代际分发与逐代际序号窗口。

公开接口：
NewMacsecKeyAgreement(cfg MacsecConfig) *MacsecKeyAgreement
Config() MacsecConfig
Join(participantID, cakID string) error
Leave(participantID string) error
ElectKeyServer() (string, error)
DistributeSessionKey(keyServerID string) (SessionKey, error)
Tick(ticks int) (int, error)
Verify(participantID string, generation int, seq uint32) (VerifyResult, error)
Lookup(participantID string) (Participant, bool)
CurrentKey() (SessionKey, bool)
Stats() MacsecStats
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. Join 要求参与者标识与连接关联密钥标识都非空；重复参与者返回 ErrParticipantExists；首个参与者确定整组的连接关联密钥，后续密钥不一致返回 ErrCakMismatch。
2. 参与者数达到 MaxParticipants 时返回 ErrParticipantBudget；失败不得留下半条记录。
3. Leave 对未知参与者返回 ErrParticipantNotFound，对已离线参与者重复调用视为成功；离线参与者不再参与选举与校验。
4. ElectKeyServer 在没有在线参与者时返回 ErrNoParticipants，否则返回在线参与者中标识最小的唯一密钥服务器，同一时刻只能有一个密钥服务器。
5. DistributeSessionKey 只允许当前密钥服务器调用，其他参与者返回 ErrNotKeyServer；成功后密钥代际加一，密钥标识由代际确定，密钥服务器记录为调用者。
6. 新代际分发后，旧代际在 OverlapTicks 个逻辑时钟内仍可校验；Tick 推进逻辑时钟，逻辑时钟达到分发时刻加 OverlapTicks 时重叠期结束，旧代际从此一律返回 ErrKeyExpired，新代际继续可用。
7. Verify 要求参与者存在且在线，否则返回 ErrParticipantNotFound 或 ErrParticipantOffline；尚未分发密钥时返回 ErrNoSessionKey。
8. Verify 的代际高于当前代际返回 ErrKeyUnknown，从未分发过的代际（包括零）也返回 ErrKeyUnknown；已经分发但重叠期结束的旧代际返回 ErrKeyExpired；当前代际始终有效。
9. 每个代际维护独立序号窗口：重复序号返回 ErrReplay，低于最高序号且差值达到 SequenceWindow 的序号视为窗口外并返回 ErrReplay，窗口内未出现过的序号可以接受。
10. 序号回绕时不得复用旧会话密钥；重叠期内新旧代际的序号空间必须彼此隔离，不得共用一个最高序号或同一张已见序号表；密钥服务器离线后选举必须收敛到唯一新服务器，不能出现双主。
11. Lookup 返回参与者记录与是否存在，CurrentKey 返回当前代际密钥与是否存在；Stats 返回参与者数、在线数、当前代际、密钥服务器、接受数、拒绝数与轮换次数；快照必须保留参与者、密钥代际、重叠截止时钟、各代际序号窗口与计数器，恢复后继续按原代际和窗口判定；Restore 拒绝空载荷或无法识别的载荷并保持现有状态。

硬约束：同一时刻只能有一个密钥服务器，选举结果必须确定（确定性）；会话密钥按代际分发，旧代际只在重叠期内可用（顺序/预算）；序号窗口外的报文一律丢弃，窗口按代际隔离（帧序/幂等）；参与者集合、重叠状态、序号窗口与计数器必须随快照往返（快照/恢复）。

请交回旧代际在重叠期前后的校验结论、序号窗口边缘的拒绝结果，以及密钥服务器离线后的选举归属。

## 运行方式

```bash
go test ./...
```
