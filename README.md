# batch61-go-safety-auth-12

模块路径：`gsb/batch61-go-safety-auth-12`
包名：`task`
实现文件：`hybrid_flow_binder.go`
用例目录：`tests/`

## 题面

混合授权流程在切换后出现前端身份令牌与后端换取结果对不上的情况：有的流程授权码先被换取，前端令牌随后才签发；有的流程两侧声明的配对摘要都为空，却仍然放行；摘要不一致时授权码也没有立即作废，仍能被再次换取。审计时还发现同一流程出现两份后端凭据，前端令牌与凭据的有效期也各自计算，超过较短期限后仍能换取。需要在模块 `gsb/batch61-go-safety-auth-12` 的文件 `hybrid_flow_binder.go` 中实现包名 `task`、核心类型 `HybridFlowBinder` 的混合授权配对：前端令牌签发、授权码单次换取、配对核对与流程作废。

公开接口：NewHybridFlowBinder(cfg HybridConfig) *HybridFlowBinder；Config() HybridConfig；SetNow(now time.Time)；StartFlow(clientID, subject string, ttl time.Duration) (Flow, error)；IssueFrontToken(flowID, digest string) (FrontToken, error)；RedeemCode(flowID, code, digest string) (BackendCredential, error)；Pairing(flowID string) (Pairing, error)；Revoke(flowID string) error；Status(flowID string) (FlowRecord, bool)；Stats() HybridStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 调用方、主体与流程有效期必须有效，调用方和主体为空或有效期非正时返回 ErrInvalidRequest；流程标识为空时前端签发与换取也返回 ErrInvalidRequest。
2. StartFlow 为一次授权生成唯一流程标识与一次性授权码，初始状态为待前端令牌，流程截止由请求有效期与授权码期限中更早者决定。
3. IssueFrontToken 对同一流程只能成功一次，重复签发返回 ErrTokenAlreadyIssued；流程不存在返回 ErrFlowUnknown，已作废返回 ErrFlowRevoked。
4. 未签发前端令牌就发起授权码换取时，流程按作废处理并返回 ErrPairingMissing，授权码不得继续使用。
5. 配对摘要任何一侧缺失时都必须拒绝并作废授权码，不得跳过核对直接放行。
6. 两侧摘要不一致时授权码立即作废、流程转为作废并返回 ErrPairingMismatch；之后任何换取都返回 ErrFlowRevoked。
7. 授权码只能换取一次，成功后重复换取返回 ErrCodeUsed；授权码不匹配返回 ErrCodeInvalid；并发换取只有一个胜者，只产生一份后端凭据，失败方不得留下部分凭据。
8. 换取成功后 Pairing 必须返回前端令牌、后端凭据与摘要的绑定记录，三者必须对应同一次流程。
9. 前端令牌与授权码的有效时段不同时，流程实际有效截止取两者中更早的时刻，超过该时刻的换取返回 ErrFlowExpired。
10. Revoke 立即作废流程与授权码；重复作废视为成功，未知流程返回 ErrFlowUnknown，作废后前端令牌与后端凭据都不得再产生。
11. 快照必须保留授权码核销、前端令牌、配对摘要与作废标记；恢复后已用授权码仍返回 ErrCodeUsed，已作废流程仍返回 ErrFlowRevoked；Stats 返回流程数、已签发前端令牌数、已换取数与作废数。
12. Restore 不接受空载荷或畸形载荷，返回 ErrBadSnapshot 且现有状态不变。

硬约束：同一授权码的并发换取只能产生一份后端凭据（并发/原子）；授权码核销与流程作废必须同序生效，作废后不得再换取（幂等/顺序）；前端令牌、授权码与后端凭据的核销关系必须按同一流程闭合；快照往返后核销与作废状态不得丢失（快照/恢复）。

请交回授权码换取与前端令牌签发的先后结论、摘要不一致后的作废范围，以及并发换取的成功计数。

## 运行方式

```bash
go test ./...
```
