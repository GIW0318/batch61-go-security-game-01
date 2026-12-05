# batch61-go-safety-sys-13

模块路径：`gsb/batch61-go-safety-sys-13`
包名：`task`
实现文件：`uefi_key_enrollment.go`
用例目录：`tests/`

## 题面

安全启动密钥库在一次证书更新后出现两种互相矛盾的结果：允许库里的旧证书已经被移除，由它签发的下游证书却仍然通过校验；禁止库追加过的证书在另一条路径上又被当作受信；同一版本的两个更新包先后生效，版本号没有继续前进。还有更新包的时刻早于库内最近一次生效时刻，却因为版本更高而被接受，审计记录无法说明哪一次更新才是当前状态。需要在模块 `gsb/batch61-go-safety-sys-13` 的文件 `uefi_key_enrollment.go` 中实现包名 `task`、核心类型 `UefiKeyEnrollment` 的密钥库登记：根、密钥交换密钥、允许库、禁止库、签名更新与版本单调。

公开接口：NewUefiKeyEnrollment(cfg UefiConfig) *UefiKeyEnrollment；Config() UefiConfig；SetNow(now time.Time)；Bootstrap(root string, version uint64, at time.Time) error；Update(pkg UpdatePackage) (UpdateResult, error)；Trusted(cert string) bool；Lookup(cert string) (CertRecord, bool)；Keys(kind string) ([]CertRecord, error)；KeyVersion() uint64；Stats() EnrollmentStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 根证书标识、版本与时刻必须有效；根为空、版本为 0 或时刻为零返回 ErrInvalidRequest；库里已有根时再次初始化返回 ErrAlreadyBootstrapped。
2. 更新包类别只能是 root、kek、allowed、forbidden 四种，其他类别返回 ErrInvalidRequest；版本必须严格大于当前库版本，否则返回 ErrVersionStale。
3. 更新包时刻不得早于库里最近一次生效时刻，否则返回 ErrTimestampStale；版本更高但时刻相同的更新包按有效处理。
4. root 更新必须由当前活动根证书签名，签名者不符返回 ErrSignerNotTrusted；kek 更新可由活动根或活动密钥交换密钥签名。
5. allowed 与 forbidden 更新可由活动根或活动密钥交换密钥签名；签名者不在当前信任集合内返回 ErrSignerNotTrusted。
6. 新增证书的签发者必须已经存在于根库、密钥交换库或允许库，否则返回 ErrParentUnknown；root 的新证书签发者为空，密钥交换密钥的签发者必须是活动根，允许库证书的签发者可以是根、密钥交换密钥或允许库证书；同一更新包内先加入的证书可以作为后加入证书的签发者；禁止库条目不要求签发者，Parent 可以为空。
7. 允许库可按更新包移除证书；移除后该证书不再受信，也不再出现在 Keys 的返回中，所有以它为签发者的下游证书链立即失效。禁止库只追加不删除，移除请求返回 ErrForbiddenImmutable；根库与密钥交换库不支持移除，返回 ErrRemoveNotAllowed。
8. 同一证书同时出现在允许库与禁止库时，禁止库优先，Trusted 返回 false。
9. 同一更新包内出现重复证书标识，或新增已经存在的证书，返回 ErrCertExists，整个包不生效，版本与库内容都不变。
10. 每个库的证书数受 MaxCertsPerDB 限制，超过返回 ErrCertLimit，整个包不生效；非正上限表示不限制。
11. 版本、最近时刻、四个库的内容与更新计数必须随快照往返；恢复后下一次更新仍要求版本严格递增，已加入禁止库的证书不得复活，已移除的证书不得重新受信。
12. Restore 不接受空载荷或畸形载荷，返回 ErrBadSnapshot 且现有状态不变；Stats 返回四个库的证书数、当前版本、接受与拒绝的更新包数。

硬约束：一次更新必须作为整体生效，失败时不得留下任何证书（并发/原子）；版本单调递增且禁止库只增不减（顺序/单调）；快照往返后版本、时刻与吊销结果必须一致，恢复不得把已吊销证书变回受信（快照/恢复）。

请交回允许库移除后的下游证书结论、禁止库追加前后的受信结果，以及同一版本并发提交时的成功计数。

## 运行方式

```bash
go test ./...
```
