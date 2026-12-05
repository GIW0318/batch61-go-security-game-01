# batch61-go-safety-vuln-07

模块路径：`gsb/batch61-go-safety-vuln-07`
包名：`task`
实现文件：`role_trust_arbiter.go`
用例目录：`tests/`

## 题面

云角色信任策略更新后，代入判定出现三种异常：通配主体只带了外部标识、没有限制来源账号，代入仍然成功；组织路径条件使用了通配写法却被当成精确匹配；同一请求命中两条声明，其中一条条件不满足，结论仍按满足的那条放行。更严重的是，新策略生效后，已经签发的凭据被重新按新策略核对，部分凭据被提前判失效。

模块 gsb/batch61-go-safety-vuln-07 的文件 role_trust_arbiter.go 需要实现包名 task、核心类型 RoleTrustArbiter，负责角色登记、策略版本起草与生效、信任声明求值、凭据签发、凭据校验以及状态快照。

公开接口：NewRoleTrustArbiter(cfg TrustConfig) *RoleTrustArbiter；Config() TrustConfig；SetNow(now time.Time)；CreateRole(roleID string) error；DraftPolicy(roleID string, statements []TrustStatement) (TrustPolicy, error)；ActivatePolicy(roleID string, version int) error；RetirePolicy(roleID string, version int) error；CurrentPolicy(roleID string) (TrustPolicy, bool)；LookupPolicy(roleID string, version int) (TrustPolicy, bool)；AssumeRole(req AssumeRequest) (Credential, error)；ValidateCredential(credentialID string) error；RevokeCredential(credentialID string) error；LookupCredential(credentialID string) (Credential, bool)；Stats() TrustStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

故障与边界：
1. 角色标识为空返回 ErrInvalidRequest；重复登记返回 ErrRoleExists；未知角色起草策略返回 ErrRoleNotFound。
2. 信任声明必须给出非空主体；声明为空或主体为空返回 ErrStatementInvalid；每份策略的声明总数与条件总数分别受配置上限约束，超限返回 ErrPolicyLimit。
3. 每次起草生成新的草稿版本，版本号从一递增，起草时刻取当前逻辑时刻，起草不改变当前生效策略；查询不存在的版本返回 false。
4. 生效操作只接受草稿版本，生效后原生效版本转为退役；对未知版本生效返回 ErrPolicyNotFound，对非草稿版本生效返回 ErrPolicyState。
5. 退役只接受当前生效版本，退役后该角色没有生效策略；对草稿或已退役版本退役返回 ErrPolicyState。
6. 代入要求角色存在、请求主体非空且当前存在生效策略；没有生效策略或没有任何声明被满足返回 ErrTrustDenied。
7. 每条声明按主体、外部标识、来源账号、来源组织四项逐项求值，只有该声明写出的条件全部满足才算满足；四项都为空的条件不构成限制。
8. 通配主体必须同时写出外部标识与来源账号或来源组织限制；通配主体的外部标识与来源条件都必须与请求一致。
9. 组织路径条件末尾的斜杠星号按路径前缀匹配，前缀边界必须落在分隔符上；普通字符串按完整相等比较。
10. 同一请求可以命中多条声明，任一条完全满足即放行；多条声明不合并条件，也不因为某条不满足而否决其他满足的声明。
11. 放行后签发绑定角色、请求主体与生效策略版本的凭据，凭据有效时段按配置时长推算，签发时刻取当前逻辑时刻；未到期且未撤销的凭据校验通过，到期时刻及之后返回 ErrCredentialExpired，已撤销返回 ErrCredentialRevoked。
12. 策略版本推进不追溯已签发凭据，凭据校验只看签发时绑定的版本、到期与撤销状态；新代入只按新的生效策略求值。快照保留角色、全部策略版本、生效状态、凭据、版本号与计数；恢复不接受空载荷或无法识别的载荷，返回 ErrBadSnapshot 且现有状态不变。统计返回角色、策略、生效策略、凭据、活动凭据、代入、拒绝与撤销计数。

硬约束：策略生效与旧版本退役必须一步完成，新代入不得落在两个生效版本之间（并发/原子）；策略版本、凭据绑定版本、到期时刻与撤销状态必须随快照往返（快照/恢复）；声明数与条件数封顶，超限失败关闭（上限/预算）；同一策略版本下相同请求的判定与错误码必须确定（确定性）。

请交回通配主体在缺少来源限制时的判定、组织路径通配写法与精确写法的差异，以及策略推进后旧凭据的校验结果。

## 运行方式

```bash
go test ./...
```
