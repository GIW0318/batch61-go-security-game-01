# batch61-go-safety-net-13

模块路径：`gsb/batch61-go-safety-net-13`
包名：`task`
实现文件：`macsec_key_arbiter.go`
用例目录：`tests/`

## 题面

连通集内两名参与者同时被配置为密钥服务器后，密钥编号从 1 重新发放，旧密钥在新密钥安装后仍能继续接收新帧；重叠窗口耗尽后接收计数仍在增长；选举结果与密钥安装分两次生效，出现短暂没有活动密钥的区间。模块 gsb/batch61-go-safety-net-13 的文件 macsec_key_arbiter.go 需要实现包名 task、核心类型 MacsecKeyArbiter，负责连通集与参与者认证、密钥服务器选举与初始密钥安装、密钥编号发放、重叠窗口、重放防护与历史解密。

公开接口：NewMacsecKeyArbiter(cfg MacsecConfig) *MacsecKeyArbiter；Config() MacsecConfig；CreateCA(caID string) error；AddPeer(caID, peerID string, priority int, sci string) error；ElectKeyServer(caID string) (SecureAssociation, error)；DistributeKey(caID, serverID string) (SecureAssociation, error)；RetireKey(caID string, keyNumber int) error；Receive(caID string, keyNumber int, sequence int64) error；DecryptHistorical(caID string, keyNumber int, sequence int64) (HistoricalFrame, error)；LookupCA(caID string) (ConnectivityAssociation, bool)；KeyState(caID string, keyNumber int) (SecureAssociation, bool)；Stats() MacsecStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. 连通集标识为空返回 ErrInvalidRequest；重复创建返回 ErrCAExists；新建连通集没有参与者、没有密钥、没有密钥服务器。
2. 参与者标识、安全通道标识不能为空，优先级不能为负；同一连通集内参与者标识与安全通道标识都不得重复；参与者数受配置上限约束，超限返回 ErrPeerLimit。
3. 密钥服务器选举取优先级数值最小者；优先级相同时比较安全通道标识，仍相同再比较参与者标识；没有参与者返回 ErrNoPeers；选举与初始密钥安装必须在同一步完成，初始密钥编号为一。
4. 只有当前密钥服务器可以发放新密钥，其他参与者调用返回 ErrNotKeyServer；密钥编号从一递增且不得回退复用。
5. 每次发放新密钥都把上一把活动密钥转为重叠状态，重叠窗口以帧数计；重叠帧数为零或负数时旧密钥立即退役。
6. 重叠期间旧密钥仍可接收，每接收一帧消耗一格重叠预算；新密钥接收不消耗；旧密钥预算耗尽后只能解密历史帧，不能再接收新帧。
7. 接收序号必须严格大于该密钥已接收的最高序号，重复或更小的序号返回 ErrReplay，且不增加接收计数、不改变最高序号。
8. 未知密钥或已退役密钥的接收返回 ErrKeyRetired，不增加接收计数。
9. 密钥服务器可以提前退役一把非活动密钥；活动密钥退役返回 ErrCannotRetireActive；重复退役同一把密钥视为成功。
10. 历史解密只允许已接收过的序号，返回带密钥编号与序号的历史帧；历史解密不改变接收计数，也不推进最高序号；超过最高序号返回 ErrNotHistorical。
11. 连通集视图返回参与者数、密钥服务器、密钥数、活动密钥编号；密钥视图返回活动、退役、重叠剩余与最高序号。
12. 快照保留参与者、选举结果、全部密钥、重叠剩余、最高序号与统计计数；恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变。

硬约束：选举结果与初始密钥安装同一步落地（并发/原子）；密钥编号单调递增，不得回退复用（顺序）；每连通集参与者数与并存密钥数封顶（上限/预算）；重叠窗口的帧序与最高序号必须随快照往返（快照/恢复、确定性）。

请交回同优先级竞选的裁决结果、重叠期间旧密钥的接收计数，以及换钥后编号与活动密钥的对应关系。

## 运行方式

```bash
go test ./...
```
