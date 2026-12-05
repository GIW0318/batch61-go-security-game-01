# batch61-go-safety-auth-09

模块路径：`gsb/batch61-go-safety-auth-09`
包名：`task`
实现文件：`scram_binding_strength_guard.go`
用例目录：`tests/`

## 题面

口令凭据的挑战交换在服务端首包回来后就被接受，但服务端随机串并不是发起端随机串的延伸；迭代次数被压到本地下限以下时交换照常继续；本端声明支持通道绑定，服务端却只给出不带绑定的机制，交换仍然按未绑定的方式完成。范围是模块 gsb/batch61-go-safety-auth-09 的 scram_binding_strength_guard.go，包名 task，核心类型 ScramBindingStrengthGuard，负责维护多个口令凭据认证交换的上下文，并按状态迁移核对随机串、迭代次数、机制选择与通道绑定数据。

公开接口：NewScramBindingStrengthGuard(cfg ScramConfig) (*ScramBindingStrengthGuard, error)；Config() ScramConfig；Begin(clientNonce string, bindingData []byte) (ScramExchange, error)；ServerFirst(exchangeID string, mechanisms []string, serverNonce string, iterations int, salt string) (ScramExchange, error)；ClientFinal(exchangeID string, proof string, bindingData []byte) (ScramExchange, error)；ServerFinal(exchangeID string, verifier string) (ScramExchange, error)；Exchange(exchangeID string) (ScramExchange, bool)；Terminate(exchangeID string, reason string) error；Stats() ScramStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 构造要求迭代次数下限至少为 1、上限不小于下限；不满足返回 ErrInvalidRequest。
2. Begin 要求发起端随机串非空；本端支持通道绑定时必须携带非空绑定数据，不支持绑定时不得携带绑定数据；每次 Begin 生成递增编号的交换上下文，状态为 client-first-sent。
3. ServerFirst 只接受处于 client-first-sent 的上下文；未知上下文返回 ErrExchangeNotFound，状态不符返回 ErrUnexpectedState。
4. 机制清单必须至少包含一个可识别机制；本端支持绑定时优先选择带绑定机制，清单里没有带绑定机制时标记弱化并终止交换，不得按未绑定机制继续；本端不支持绑定时只能选择不带绑定的机制，清单里只有带绑定机制时返回 ErrNoUsableMechanism。
5. 服务端随机串必须以发起端随机串为前缀；不满足时把交换标记为终止、记录终止原因并返回 ErrNonceMismatch。
6. 迭代次数必须落在配置上下限内；越界时把交换标记为终止、记录终止原因并返回 ErrIterationOutOfRange。
7. 服务端首包成功后交换进入 server-first-received，保存服务端随机串、迭代次数、机制名与盐值。
8. ClientFinal 只接受处于 server-first-received 的上下文；证明为空返回 ErrInvalidRequest；同一上下文的第二个末包必须被丢弃，不得改变状态或计数。
9. 使用带绑定机制时，末包提供的绑定数据必须与 Begin 时保存的绑定数据逐字节相等；不相等时终止交换并返回 ErrBindingMismatch，不得改走不带绑定的机制；使用不带绑定机制时末包不得携带绑定数据。
10. 末包成功后交换进入 client-final-sent；ServerFinal 只接受该状态，验证串为空返回 ErrInvalidRequest，成功后进入 completed。
11. 终止操作把仍处于活动状态的交换标记为 terminated 并记录原因；未知上下文返回 ErrExchangeNotFound；统计给出创建数、活动数、完成数、终止数与弱化标记数。
12. 快照必须保留每个交换的编号、状态、随机串、迭代次数、机制、盐值、绑定数据、弱化标记、配置与统计；Restore 拒绝空载荷或损坏载荷，返回 ErrBadSnapshot，且现有上下文不变。

硬约束：同一交换上下文的状态迁移必须原子且第二个末包不得生效（并发/原子）；随机串前缀与迭代上下限必须失败关闭（失败关闭/上限）；机制选择与弱化标记只由配置和清单决定，不随清单排列变化（确定性/顺序）；快照往返后可继续完成交换（快照/恢复）。

请交回随机串前缀不符与迭代越界两种终止后的上下文状态、绑定数据不一致时的终止理由，以及快照恢复后继续完成交换的结果。

## 运行方式

```bash
go test ./...
```
