# Legato Gateway

**让团队看清一次模型请求为什么换路、为什么停止，并能在不重建网关的情况下修改下一次决策。**

[English](README.md) · [快速开始](docs/quickstart.zh-CN.md) · [配置包规范](docs/packages.md) · [运行手册](docs/operations.md) · [架构](docs/architecture.md) · [验证记录](docs/verification.md)

Legato 是一个可自托管的 Go 网关，使用 PostgreSQL 保存执行记录。随包提供 Chat Completions、Responses 和 Messages 的受限文本配置包，支持普通 JSON 和 SSE 流式响应。协议和连接通过离线包加载，空白宿主没有默认模型或供应商路由。

**[v0.13.0](docs/releases/v0.13.0.md)** 提供 [Responses 三轮对话示例](docs/quickstart.zh-CN.md#由客户端带回历史消息)。客户端通过 `store: false` 把普通回包和流式终帧中的已完成消息带回下一轮。1.13.0 示例包最多接受 16 条这类消息。[存储式续问](docs/quickstart.zh-CN.md#本机体验两轮续问)需另行批准。从 v0.12.0 升级时数据库仍为 018。

**[v0.12.0](docs/releases/v0.12.0.md)** 提供可选的[单条查询示例](docs/quickstart.zh-CN.md#本机核对查询回包)。查询可附带一条文本消息。站点可以保留完整回包，也可以只返回正文和引用。无论有多少条引用，上游都必须明确报告调用一次。从 v0.11.0 升级时数据库仍为 018，需另行批准新包才能启用。

**[v0.11.0](docs/releases/v0.11.0.md)** 提供可选的 [Responses 两轮续问示例](docs/quickstart.zh-CN.md#本机体验两轮续问)。模拟器记住一个示例词。确认交付和结算后，带 `previous_response_id` 的续问只能发往原目标。执行[迁移 018](docs/operations.md#upgrade-an-existing-site) 前请先备份，升级后的数据库无法原地降回 v0.10.0。

**[v0.10.0](docs/releases/v0.10.0.md)** 提供可选的 [Chat 示例](examples/chat-turns.json)。客户端可以回填已完成的函数调用及结果，再单独指定本轮可用的函数。输出上限有两种写法，每次只用一种。启用前可按[快速开始](docs/quickstart.zh-CN.md#离线核对一轮工具调用)离线核对。

**[v0.9.0](docs/releases/v0.9.0.md)** 新增[公开摘要与函数调用的组合示例](docs/packages.md#summaries-and-function-calls)。客户端可以在下一轮回传摘要、已完成的调用及其结果。已计入输出总量的明细不会重复收费。启用前请核对[流式验收范围](docs/verification.md#public-summaries-with-calls)。

**[v0.8.1](docs/releases/v0.8.1.md)** 减少了重复解析请求和访问数据库的次数。单笔结算阻塞时，另一个处理器可以继续领取其他待办。参见[恢复验证](docs/verification.md#request-parsing-and-settlement)和[连接数预算](docs/operations.md#start-and-inspect)。

**v0.8.0 新增[受限函数调用配置包](docs/packages.md#local-function-example)，可用于 JSON 和命名事件流。** 配置包声明允许的函数名和必填文本参数。客户端可回传已完成的调用，再为本轮单独授权。网关逐项核对交错的参数片段和最终结果，不会执行函数。详见[回环验证范围](docs/verification.md#function-calls-and-returned-history)。

**v0.7.0 支持按需启用[有序文本事件](docs/packages.md#ordered-single-text-streams)、[单回答流](docs/packages.md#single-answer-marker-streams)和[账户只读模型目录](docs/account-v1.md#read-only-template-catalog)。** 协议与连接器共同批准后，可在已发送角色帧、等待末尾用量时[提前显示首段正文](docs/packages.md#early-text-after-a-role-frame)。原协议包保留原有分帧方式。升级前请阅读[迁移 017 的注意事项](docs/operations.md#upgrade-an-existing-site)。

**v0.6.0 新增[按次计量的记录查询](docs/packages.md#single-call-records)。** 一笔有界 JSON 查询可以返回多条记录。只有连接器明确确认调用一次、响应完成交付后，才可按次向客户收费。可以用测试钱包或安装[本地账户扩展](docs/account-v1.md#single-call-extension)。启用前请先升级数据库及严格解析回执的客户端。

**使用示例包的站点**请按[升级步骤](docs/operations.md#upgrade-response-guards)更新响应校验，拒绝同时报告成功和错误的结果。旧站点仍使用原归档和摘要，须显式批准更新。

**v0.5.1 支持带独立写入期限的 HTTP/1 直连复用。** 已固定目标地址、未使用代理的发送器最多保留一条空闲连接。每笔请求仍须重新取得许可，超过期限就停止写入，结果不明时不重发。请核对[使用条件](docs/operations.md#egress-and-cost)和[验证记录](docs/verification.md#direct-connection-write-windows)。

**v0.5.0 增加了可在隔离环境接入的[本地账户契约](docs/account-v1.md)。** 新站可以单独安装账户实现，在同一个 PostgreSQL 数据库中核验客户权限、按批准额度预留，再按实际交付结算。默认仍使用[测试钱包](docs/operations.md#shared-test-wallets)。真实客户流量、收付款和资产迁移需要单独验收。

**验证客户端兼容性时**，可以先试[模型发现](docs/operations.md#client-model-discovery)、[入口别名](docs/operations.md#standalone-route-aliases)和[多轮文本](docs/verification.md#multi-turn-text-inputs)。协议包还能显式声明已完成的函数调用历史或受限的[公开摘要](docs/packages.md#public-summaries-at-completion)。换包前请核对实际输入和输出结构。

**共用连接包的目标会一起暂停。** 当上游响应缺少必要用量、计量冲突，或流正常结束却缺少约定终帧时，使用同名连接包的目标都会[暂停接单](docs/operations.md#connector-suspension)。升级后这条规则也适用于已有的暂停记录。恢复服务前请核对受影响的线路。

**升级已有站点前**，请验证备份能恢复，排空在途请求并停止所有旧版写入进程。迁移 014 和 015 分别记录入口归属和固定账户类型。迁移 016 区分按次报价与按 token 报价。v0.5.0 之前的版本未保存完整路径历史，请先盘点旧入口，重新批准当前站点后再增加别名。完整发布会重置手动绑定并重新开放已暂停的目标。请核对[升级步骤](docs/operations.md#upgrade-an-existing-site)和[演练记录](docs/verification.md#account-authority-upgrade)。

**凡是协议中声明了 `request.tools` 的站点，都要先检查协议版本。** 即使只转发文本、目标设置了 `tools: false`，共享旧版 Chat 1.0.1 也需要升级。请按[升级说明](docs/packages.md#tool-output-authorization)一起更新共享协议的所有连接包、摘要和站点审批。

## 体验策略工作台

从工具包启动[本机演示](docs/studio.zh-CN.md)，只需本地测试用 PostgreSQL。管理端能查看请求为什么换路、何时停止。打开**策略与范围**，在**查看与试跑**中点选条件、线路和切换节点，看修改前后的结果。先在用户端为一把 Key 选择预设，再到管理端核对分组变更会影响哪些 Key，最后回滚。

在**连接与模型**中选择**展开核对**，查看模型别名、共享余额和上游槽位占用。个人工作台可以显示[管理员提供的预设说明](docs/control.md#issue-and-revoke-access)，并解释如何恢复继承。管理端的演示还会显示一条更便宜的线路为什么会被区域授权排除。

[管理端和用户端](web/README.md)可以单独构建、部署和替换，各自使用独立的[管理授权](docs/control.md)。网关可以脱离两个页面运行。

## 先看一次选路

从[发布页](https://github.com/Richyyyyyyyyy/legato-gateway/releases/latest)下载适合本机的归档。在解压目录执行以下命令，无需启动服务、配置密钥或安装数据库。

```powershell
.\legato.exe preview -file .\examples\preview.json
```

示例优先选择已有会话的 `a`。只有它明确拒绝执行，才允许换到另一故障域的 `b`。`c` 更便宜，但处理区域不符合授权条件。把 `facts.tools` 改为 `true`，可以看到工具请求最多尝试一次。

[快速开始](docs/quickstart.zh-CN.md)会带你用模拟上游复现换路、查账和回滚，再接入本地真实模型。

## 失败后能不能再发一次？

| 网关掌握的事实 | 处理结果 |
| --- | --- |
| A 返回已批准的明确未执行回执 | 策略允许且授权、时间和剩余额度都满足时，可以选择 B。 |
| A 可能已受理，连接随后中断 | 记录结果不明，停止重发。 |
| 客户端已收到部分工具参数 | 中断当前流，不能把 B 的输出拼接进来。 |
| 生成完成，网关在写出终帧时崩溃 | 保留用量证据，恢复时只核对原回执。 |

## 哪些内容可以独立修改？

- **配置包**描述字段映射、流事件边界、用量单位和拒绝依据。多个连接可以共享一份协议。
- **调度策略**组合条件、会话偏好、优先级、采购占额上限和尝试次数。离线预演和历史回放都不会再次调用模型。
- **生效范围**默认选一把 Key。管理员可在高级范围里选择多把 Key、显式分组或站点默认值。发布前先核对影响，回滚也会生成新版本。

[严格委托](docs/delegation.md)允许原入口保留客户计费权。同机单发模式可以要求网关在等待容量后、实际发送前再次向入口确认权限。查询、取消和入口回执分别处理。委托中的第二次尝试仅供[回环演练](docs/delegation.md#optional-loopback-exercise)。可选的负载与价格排序见[调度配置](docs/ranking.md)。

[采购核对](docs/procurement.md)按每次尝试查账。查不到供应商最终费用时保留待核金额。确认超支后，该采购池停止新增采购，在途请求仍能收尾。

宿主负责授权、出站控制、发送许可、交付凭据和核销。普通模型 Key 没有管理权限。运行方可以用 `legato trace -id ID` 查询一次请求，用 `legato export -key ID` 导出指定测试账户的分录。

## 构建与贡献

使用 Go 1.27.5 和 PostgreSQL 17。执行 `go build -o legato.exe ./cmd/legato` 构建空白宿主。检查方法见[贡献指南](CONTRIBUTING.md)，已完成的验证和待验收范围见[开发路线](docs/roadmap.md)。

## 许可证

核心采用 [AGPL-3.0-only](LICENSE)，附加 [Legato 插件许可例外 1.0](PLUGIN-EXCEPTION.md)，允许商用。第三方可以开发、分发和销售符合条件的独立闭源插件，无需公开插件源码或购买核心商业许可。

如需闭源分发核心，或修改核心后对外提供服务并保留修改源码，请参阅[商业授权说明](LICENSING.md)。向本仓库提交的外部贡献在合并前须签署[贡献者许可协议](CLA.md)。仅独立发行插件无需签署。
