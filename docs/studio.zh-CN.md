# 本地策略工作台

[English](studio.md) · [管理 API](control.md) · [示例站点](../examples/fixture.json)

用两个浏览器标签页，先看一次请求为什么换了线路，再给一把 Key 单独设置策略，观察它在分组发布时会发生什么。两个页面都会调用 Legato 管理 API，变更写入临时 PostgreSQL 数据库。工作台与网关分开运行，只在启动时连接本机的合成上游。

## 从工具包启动

请使用核验过的发行包或可信的本地构建，资源文件名里的哈希无法证明文件来源。终端将显示两枚临时令牌，请勿将输出写入共享日志。

在私人终端进入**工具包解压根目录**，保留 `examples/` 和两套 `web/*/dist/` 目录。单独的网关可执行文件不包含工作台。

请使用专供测试的本机 PostgreSQL 17 实例。需要有 `CREATEDB` 权限的角色和一个已有的维护库。维护库名称以 `test_` 开头，后面跟字母、数字或下划线。连接地址示例为 `postgresql://studio@127.0.0.1:5432/test_lab?sslmode=disable`。如果需要密码，在下方隐藏输入的提示中，给角色名后面加上英文冒号和经过 URL 编码的密码。只接受 `127.0.0.1`，默认端口为 5432，唯一可选的查询参数是 `sslmode=disable`。工作台使用本机回环地址上的明文 TCP 连接，忽略 `PG*` 环境设置，不读取 `LEGATO_DATABASE_URL`。

在 PowerShell 7.1 或更高版本中运行以下命令，按提示输入测试库地址。

```powershell
$env:LEGATO_LAB_DATABASE_URL = Read-Host '本地测试库地址' -MaskInput
try { .\tools\legato-studio.exe } finally { Remove-Item Env:LEGATO_LAB_DATABASE_URL }
```

使用 Bash 时运行以下命令。

```bash
read -rsp '本地测试库地址 > ' LEGATO_LAB_DATABASE_URL
echo
export LEGATO_LAB_DATABASE_URL
./tools/legato-studio
unset LEGATO_LAB_DATABASE_URL
```

手动打开终端显示的两个网址，保留原来的主机名和随机端口。将 **Admin token** 后的令牌粘贴到 `admin.localhost`，将 **User token** 后的令牌粘贴到 `user.localhost`。如果无法连接，请使用能将这两个名字解析到本机的浏览器，并让它们绕过代理。不要把令牌放进网址、日志或截图。重新加载页面后需再次登录。

## 试一次单独指定和分组发布

1. 在管理端的**请求诊断**里按状态找到 `one` 的两笔请求。打开**已完成**，看 `a` 明确拒绝后如何换到 `b`。再打开**待核实**，看为什么 `a` 可能已执行时不能重发。两笔请求里，`c` 的采购上限更低、优先级更高，但超出授权区域，始终没有收到请求。成功写入的记录来自内存中的模拟客户端。待核实请求的预留额在 60 秒后到期，可刷新查看结算结果。
2. 打开**策略与范围**，在**优先沿用会话，工具仅一次**（`session`）上点**查看与试跑**。选择模型 `sample`，输出上限填 `4`，比较普通文本和工具调用。试跑不会访问上游。也可以编辑并批准新策略，发布前现有绑定保持不变。
3. 切到个人工作台的**我的 Key**，为 `one` 选择**按线路优先级选择。只尝试一次，不换线。**（`once`）并确认。它同时改变了首选排序和换线规则。`session` 优先沿用会话，非工具请求明确未受理时才可能换线一次。个人工作台只显示 `one`。切回原预设仍属于单独指定。恢复继承需要管理员清除该 Key 的单独指定。
4. 回到管理端，点击页面内的**刷新**。在**策略与范围**里找到**采购上限较低，仅一次**（`economy`），点**应用策略**，展开**高级范围（实验）**，点**按分组**，选择 **Lab pair**，再点**查看影响**。核对 `two` 会切换策略，`one` 仍保留单独设置。填写测试原因后确认。
5. 在**发布记录**里预览刚才那次分组变更的回滚影响并确认。系统会生成新版本，恢复分组之前的设置。`one` 的单独设置和旧请求的证据都保留。工作台不开放推理接口。

## 停止或重置

按 Ctrl+C 停止，或等待 30 分钟自动结束。工作台从 `template0` 创建独立的 `test_studio_…` 数据库，在新库里建表。清理前会复核数据库 OID 和临时授权文件的身份。遇到不一致会保留该对象并提示人工核查。身份核对和删除分两步执行，请使用独立测试实例和私有临时目录，运行期间不要并发改名、重建或替换对象。维护库里不会新增表或业务数据。强制结束进程或数据库中断时，临时库可能残留。手动清理前，对照终端输出核实完整库名，并确认对应进程已停止。重新运行会生成全新的数据和令牌。

## 从源码构建

使用 Go 1.27.5 和 `web/package.json` 指定的 Node.js、pnpm 版本，在源码根目录运行以下命令。Windows 下给输出文件名加上 `.exe`。Go 工具可独立编译，启动时再读取前端构建产物。

```sh
go build -o tools/legato-studio ./engineering/cmd/studio
cd web
pnpm install --frozen-lockfile --ignore-scripts
pnpm build:admin
pnpm build:user
cd ..
```

完成后按上面的工具包步骤启动。运行 `go test -race ./engineering/cmd/studio` 可检查启动器。PostgreSQL 用例需要格式相同的 `LEGATO_TEST_DATABASE_URL`。测试会自行生成小型静态站点，不依赖 Node.js。
