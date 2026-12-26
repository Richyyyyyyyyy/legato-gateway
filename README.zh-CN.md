# Legato Gateway

**让团队看清一次模型请求为什么换路、为什么停止，并能在不重建网关的情况下修改下一次决策。**

[English](README.md) · [快速开始](docs/quickstart.zh-CN.md) · [配置包规范](docs/packages.md) · [运行手册](docs/operations.md) · [架构](docs/architecture.md) · [验证记录](docs/verification.md)

Legato 是一个可自托管的 Go 网关，使用 PostgreSQL 保存执行记录。首版提供 Chat Completions 和 Responses 的受限文本配置包，支持普通 JSON 和 SSE 流式响应。协议和连接通过离线包加载，空白宿主没有默认模型或供应商路由。

**v0.1.0 适合独立试用，使用测试额度。** 真实资金结算、现有网关的付费委托和全部模型接口兼容性尚未放行。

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
- **策略绑定**决定一把 Key 使用哪份获批策略。更新时校验基线版本，回滚也会生成新版本。

宿主负责授权、出站控制、发送许可、交付凭据和核销。普通模型 Key 没有管理权限。运行方可以用 `legato trace -id ID` 查询一次请求，用 `legato export -key ID` 导出指定测试账户的分录。

## 构建与贡献

使用 Go 1.27.5 和 PostgreSQL 17。执行 `go build -o legato.exe ./cmd/legato` 构建空白宿主。检查方法见[贡献指南](CONTRIBUTING.md)，已完成的验证和待验收范围见[开发路线](docs/roadmap.md)。

## 许可证

核心采用 [AGPL-3.0-only](LICENSE)，附加 [Legato 插件许可例外 1.0](PLUGIN-EXCEPTION.md)，允许商用。第三方可以开发、分发和销售符合条件的独立闭源插件，无需公开插件源码或购买核心商业许可。

如需闭源分发核心，或修改核心后对外提供服务并保留修改源码，请参阅[商业授权说明](LICENSING.md)。向本仓库提交的外部贡献在合并前须签署[贡献者许可协议](CLA.md)。仅独立发行插件无需签署。
