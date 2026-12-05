# batch61-go-safety-net-14

模块路径：`gsb/batch61-go-safety-net-14`
包名：`task`
实现文件：`ldap_bind_channel_guard.go`
用例目录：`tests/`

## 题面

目录接入从明文迁移到传输层保护后，绑定请求的签名要求没有随连接建立时的策略固定下来：旧连接在策略收紧后开始拒绝正常绑定，新连接却漏过签名检查；通道绑定值在引用跳转后被源连接的值代替；源连接获得的豁免被带到了跳转目标。模块 gsb/batch61-go-safety-net-14 的文件 ldap_bind_channel_guard.go 需要实现包名 task、核心类型 LdapBindChannelGuard，负责连接登记、策略代际、通道绑定、绑定求值、引用跳转与快照。

公开接口：NewLdapBindChannelGuard(cfg LdapGuardConfig) *LdapBindChannelGuard；Config() LdapGuardConfig；Policy() LdapPolicy；SetPolicy(p LdapPolicy) int；NewConnection(connID, securityLayer string) error；SetChannelBinding(connID, value string) error；SetExempt(connID string, exempt bool) error；Bind(req LdapBindRequest) (LdapBindResult, error)；FollowReference(sourceConnID, targetConnID string) error；LookupConnection(connID string) (LdapConnection, bool)；Stats() LdapStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. 连接标识不能为空，安全层只接受 plaintext 与 tls；重复连接返回 ErrConnectionExists；新连接记录创建时的策略代际并处于活动状态。
2. 目录策略初始为一号代际；每次设置策略把代际加一并返回新代际；已有连接保留创建时的代际，只有新建连接使用当前代际。
3. 通道绑定只对 tls 连接可用，明文连接返回 ErrChannelUnavailable；绑定值为空返回 ErrInvalidRequest；相同值重复写入视为成功，不同值返回 ErrChannelMismatch。
4. 豁免以连接为单位，开启或关闭只影响该连接，不复制到引用目标；未知连接返回 ErrConnectionNotFound。
5. 策略要求签名时，未签名绑定返回 ErrBindRejected；匿名绑定同样拒绝且不建立会话，并计入匿名拒绝数。
6. 策略要求通道绑定时，连接必须已有通道绑定值，且请求携带的值与连接值完全一致，否则返回 ErrBindRejected。
7. 同一连接同一凭据重复绑定返回相同会话标识，不新增绑定；同一连接改绑其他身份返回 ErrAlreadyBound；用户名或口令为空返回 ErrInvalidRequest。
8. 每连接绑定尝试数受配置上限约束，达到上限后返回 ErrBindLimit，不再进入策略求值；失败尝试也计入尝试数。
9. 引用跳转创建目标连接：沿用源连接的安全层，使用当前策略代际，不继承源连接的豁免与通道绑定，跳数加一；跳数超过配置上限返回 ErrReferenceLimit。
10. 源连接已豁免而目标未豁免时，目标必须重新满足当前策略；目标若单独获得豁免，则按目标自身状态判定，不反向影响源连接。
11. 通道绑定比较按连接记录的端点值逐字节进行；摘要算法协商边界不构成豁免，也不改变绑定要求。
12. 快照保留策略历史、当前代际、连接、绑定身份、尝试数、豁免、引用跳数与统计计数；恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变。

硬约束：策略代际切换只对新建连接一次性生效，已有连接的代际与判定不得被改写（并发/原子）；同一连接同一凭据的重复绑定必须返回同一会话（幂等/顺序）；每连接尝试数与引用跳数封顶，超限失败关闭（上限/预算）；快照恢复后策略历史与连接代际必须逐项一致（快照/恢复）。

请交回策略收紧前后新旧连接的绑定结论、引用跳转后目标连接的策略代际，以及绑定尝试达到上限时的拒绝计数。

## 运行方式

```bash
go test ./...
```
