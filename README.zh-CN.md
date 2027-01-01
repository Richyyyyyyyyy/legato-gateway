# Legato Gateway

**让团队看清一次模型请求为什么换路、为什么停止，并能在不重建网关的情况下修改下一次决策。**

[English](README.md) · [快速开始](docs/quickstart.zh-CN.md) · [配置包规范](docs/packages.md) · [运行手册](docs/operations.md) · [架构](docs/architecture.md) · [验证记录](docs/verification.md)

Legato 是一个可自托管的 Go 网关，使用 PostgreSQL 保存执行记录。随包提供 Chat Completions、Responses 和 Messages 的受限文本配置包，支持普通 JSON 和 SSE 流式响应。协议和连接通过离线包加载，空白宿主没有默认模型或供应商路由。

[v0.18.0](docs/releases/v0.18.0.md) 新增可选的[工具结果纯文本分块](docs/packages.md#text-arrays-in-tool-results)，可在本机[重建示例包](docs/quickstart.zh-CN.md#重建工具结果包)。使用受管按张账户时，可以另行批准[单张 PNG 的 HTTPS 直连](docs/packages.md#direct-https-for-one-png)。随附图片示例仍只访问本机回环。

**所有站点使用[数据库 019](docs/operations.md#upgrade-an-existing-site)。** 从 v0.16.0 或 v0.17.0 升级沿用原库，批准新声明前先更新读取程序。从 018 升级前须停写、停止恢复任务并验证备份可以还原。要求 018 的旧程序无法打开 019。

## 选择一个示例

| 目标 | 从这里开始 |
| --- | --- |
| 单张图片 | [按实际输出核对一张 PNG](docs/packages.md#one-measured-png)，使用测试钱包，或独立审批安装[按张账户扩展](docs/account-v1.md#single-image-extension)。 |
| 核对断流 | 试用[流式文本动作](docs/quickstart.zh-CN.md#核对流式动作)，对照[同步动作](docs/quickstart.zh-CN.md#重提固定动作请求)的回执。 |
| 多轮对话 | [由客户端带回完整消息](docs/quickstart.zh-CN.md#由客户端带回历史消息)，或用[存储引用](docs/quickstart.zh-CN.md#本机体验两轮续问)向原目标续问。 |
| 传递函数调用 | 发送 [Chat 历史与结果](docs/quickstart.zh-CN.md#离线核对一轮工具调用)，或核对 Responses 的[公开摘要与函数调用](docs/packages.md#summaries-and-function-calls)。网关不会执行函数。 |
| 按次计量 | 返回[一组记录](docs/packages.md#single-call-records)或[正文和引用](docs/quickstart.zh-CN.md#本机核对查询回包)。上游必须明确报告调用一次。 |
| 流式文本 | 核对[事件顺序](docs/packages.md#ordered-single-text-streams)、[回答标记](docs/packages.md#single-answer-marker-streams)和[首段正文的交付条件](docs/packages.md#early-text-after-a-role-frame)。 |
| 接入账户 | 先用[测试钱包](docs/operations.md#shared-test-wallets)。新站也可在同一 PostgreSQL 库内选择[本地账户服务](docs/account-v1.md)。真实开户与支付另行验收。 |
| 检查延迟与恢复 | 查看[直连复用](docs/verification.md#direct-connection-write-windows)、[单笔结算受阻时的恢复](docs/verification.md#request-parsing-and-settlement)及[连接数预算](docs/operations.md#start-and-inspect)。 |

更换版本前请查阅[历次发行说明](docs/releases)、[响应校验升级](docs/operations.md#upgrade-response-guards)和[数据库升级步骤](docs/operations.md#upgrade-an-existing-site)。旧程序无法读取新增声明。仅回退配置包时，继续使用与升级后数据库兼容的程序。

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
