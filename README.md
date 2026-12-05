# batch61-go-safety-auth-02

模块路径：`gsb/batch61-go-safety-auth-02`
包名：`task`
实现文件：`authn_request_flag_arbiter.go`
用例目录：`tests/`

## 题面

同一认证请求同时携带强制重新认证与被动模式时，裁决模块曾让被动模式优先，返回无被动结果，依赖方据此把本应重新登录的用户当成无需交互；会话年龄恰好达到时效上限时又被判为仍然新鲜；断言消费点索引越界也被当成无被动结果，而不是请求错误。这些现象说明认证请求的标志组合、会话时效与请求本身是否可用没有得到一次性裁决。需要在模块 gsb/batch61-go-safety-auth-02 的文件 authn_request_flag_arbiter.go 中实现包名 task、核心类型 AuthnRequestFlagArbiter 的认证请求标志裁决：登记登录会话、规范化请求标志、按会话时效给出成功、需要重新认证、无被动结果或请求错误。

公开接口：NewAuthnRequestFlagArbiter(cfg ArbiterConfig) *AuthnRequestFlagArbiter；Config() ArbiterConfig；SetNow(now time.Time)；Now() time.Time；RegisterSession(sessionID string, authenticatedAt time.Time) error；EndSession(sessionID string) error；Submit(req AuthnRequest) (ArbiterResult, error)；Result(requestID string) (ArbiterResult, bool)；ForgetRequest(requestID string) error；Stats() ArbiterStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：1) 会话标识为空或认证时刻为零值时，登记返回 ErrInvalidRequest；重复登记同一会话返回 ErrSessionExists；结束不存在的会话返回 ErrSessionNotFound，结束时会话标识为空也返回 ErrInvalidRequest。2) 裁决只在 SetNow 注入的时刻上进行，时刻前移或后移都必须给出同一判定，不读系统时钟。3) 请求标识为空、请求索引为负或索引总数为负时返回 ErrInvalidRequest，且不记录任何裁决。4) 请求携带未定义的标志位时裁决为请求错误，并且只记录一条裁决。5) 强制重新认证与被动模式同时置位时必须整单拒绝为请求错误，不得让任一方优先。6) 请求索引大于等于索引总数时必须裁决为请求错误，不能退化成无被动结果。7) 被动模式只在会话新鲜时成功；没有会话、会话已过期或会话年龄超过时效上限时返回无被动结果，被动请求不得触发任何交互式认证。8) 请求带有强制重新认证时，即使会话仍然新鲜，也必须返回需要重新认证。9) 没有标志时，新鲜会话返回成功，过期或缺失会话返回需要重新认证；会话年龄恰好等于时效上限按需要重新认证处理，只有严格小于上限才算新鲜。10) 同一请求标识只裁决一次；重复提交返回首次裁决并把重放标记置为真，不产生第二条裁决，也不占用新的裁决额度。11) MaxDecisions 只限制新的请求标识，达到上限返回 ErrDecisionBudget 且不落记录；重复提交已有标识仍然返回首次裁决；ForgetRequest 删除裁决后允许重新裁决，遗忘不存在的标识返回 ErrRequestNotFound。12) Stats 统计会话数、裁决数、各结果计数与重放次数；快照保留配置、注入时刻、会话与全部裁决，恢复后重复提交仍返回首次裁决；Restore 拒绝空载荷或无法识别的载荷并返回 ErrBadSnapshot，现有内容不变。

硬约束：同一标志组合只能得到一种裁决，且与字段书写顺序无关（确定性）；每个请求标识只裁决一次，并发提交同一标识只能产生一个首次裁决（并发/原子）；被动请求不得触发任何交互式认证（失败关闭）；裁决记录受上限约束，超限必须失败关闭（上限/预算）。请交回强制重新认证与被动模式同时出现时的裁决、会话年龄落在时效上限时的结论，以及同一请求标识重复提交前后的裁决计数。

## 运行方式

```bash
go test ./...
```
