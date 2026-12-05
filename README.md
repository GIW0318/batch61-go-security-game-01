# batch61-go-safety-auth-11

模块路径：`gsb/batch61-go-safety-auth-11`
包名：`task`
实现文件：`est_enrollment_broker.go`
用例目录：`tests/`

## 题面

设备证书登记服务在换发时出现了两类相互矛盾的记录：一部分设备已经拿到新证书，旧序列号却仍被当作有效材料再次换发；另一部分设备在旧证书已经超过有效时段后仍被直接签发，跳过了首次登记才需要的口令核销。结果是同一台设备出现两张活动证书，签发代际也出现回退，审计记录无法判断哪一张才是当前有效。需要在模块 `gsb/batch61-go-safety-auth-11` 的文件 `est_enrollment_broker.go` 中实现包名 `task`、核心类型 `EstEnrollmentBroker` 的设备证书登记：受理首次登记与持旧证书的再登记，维护签发代际、签发者链、口令核销与证书状态。

公开接口：NewEstEnrollmentBroker(cfg EstConfig) *EstEnrollmentBroker；Config() EstConfig；SetNow(now time.Time)；RegisterIssuer(name string) error；IssuePasscode(deviceID, passcode string, expiresAt time.Time) error；Submit(req EnrollmentRequest) (EnrollmentResult, error)；Status(deviceID string) (EnrollmentRecord, bool)；Cert(serial string) (CertRecord, bool)；Revoke(serial string) error；Rollback(deviceID, serial string) error；Stats() EnrollmentStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 设备标识、主体与备用名列表必须逐项非空且备用名不重复，否则返回 ErrInvalidRequest。
2. 首次登记必须携带未核销且未过期的口令；口令核销后再次提交返回 ErrPasscodeSpent，不存在或已过期返回 ErrPasscodeInvalid；同一设备同一口令重复签发返回 ErrPasscodeExists，签发时截止必须晚于当前时刻，否则返回 ErrInvalidRequest。
3. 再登记必须携带旧证书序列号；序列号不存在返回 ErrCertUnknown，证书不属于该设备或主体不一致返回 ErrOldCertMismatch。
4. 旧证书已吊销时，携带旧序列号的申请返回 ErrCertRevoked，必须改走首次登记路径并重新提供口令。
5. 设备名列表只能落在策略允许的类型内；出现策略外类型时整单拒绝并返回 ErrSANPolicy，不得裁剪后继续签发。
6. 旧证书已超过有效时段时，再登记必须退回首次登记路径并核销口令；按旧证书直接签发一律拒绝。
7. 签发结果必须带签发者、签发者链、代际与有效时段；首次代际为 1，再登记为当前代际加一，旧证书同时转为已替换，已替换证书再次用于再登记返回 ErrCertReplaced。
8. 同一设备任一时刻只能有一张活动证书；Rollback 只接受当前活动证书，指向旧代际返回 ErrGenerationRollback 且不得改动任何证书状态；设备不存在返回 ErrDeviceUnknown，证书不存在返回 ErrCertUnknown。
9. 登记材料不足，例如旧证书的签发者尚未登记为受信时，申请进入挂起并记录原因，不签发证书；挂起申请超过挂起期限后失效，若该申请携带口令，口令不核销也不保留。
10. 并发提交同一口令只能有一个成功并签发一张证书，其余返回 ErrPasscodeSpent，设备代际只加一；并发用同一旧证书再登记同样只能成功一次。
11. 快照必须保留受信签发者、口令核销、设备代际、活动证书以及已替换和已吊销证书；恢复后下一次签发从恢复出的代际继续递增，旧代际证书不得重新可用；Stats 返回设备数、已签发数、挂起数、拒绝数、已发口令数与已核销口令数。
12. Restore 不接受空载荷或畸形载荷，返回 ErrBadSnapshot 且现有状态不变。

硬约束：同一口令的并发提交只能产生一次签发（并发/原子）；签发代际单调递增，回滚不得复活旧代际（顺序/单调）；快照往返后代际、核销与证书状态必须一致（快照/恢复）。

请交回首次登记与再登记的代际变化、被替换与被吊销证书的再登记结论，以及并发提交同一口令时的成功计数。

## 运行方式

```bash
go test ./...
```
