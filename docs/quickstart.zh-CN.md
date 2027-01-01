# 从一笔请求开始

[项目介绍](../README.zh-CN.md) · [英文版与 Linux 容器示例](quickstart.md) · [运行说明](operations.md) · [配置包规范](packages.md)

不用外部 API Key 就能跑完这套示例。第一步只要可执行文件和一个 JSON 文件。真正转发请求时需要一个空的 PostgreSQL 17 数据库和本地上游。以下命令使用 Windows PowerShell。

## 下载与离线预演

v0.20.0 发布后，从[发布页](https://github.com/Richyyyyyyyyy/legato-gateway/releases/latest)下载适合本机架构的压缩包和 `SHA256SUMS`。以 Windows x64 为例，在下载目录执行以下命令。

```powershell
$file = 'legato-v0.20.0-windows-amd64.zip'
$hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $file).Hash
$line = Get-Content .\SHA256SUMS | Where-Object { $_.EndsWith("./$file") }
if (-not $line -or $hash -ne ($line -split '\s+')[0]) { throw '校验失败' }
Expand-Archive -LiteralPath $file -DestinationPath .\legato-trial
Set-Location .\legato-trial\legato-v0.20.0-windows-amd64
.\legato.exe version
.\legato.exe preview -file .\examples\preview.json
```

预演会优先选择 `a`。只有拿到明确未执行的拒绝回执，才允许选择 `b`。复制一份示例，把 `facts.tools` 改成 `true` 再试，结果会变成最多一次。整个过程无需连接数据库或上游。

## 离线核对模型计量

在工具包目录新开一个 PowerShell 窗口。以下命令只使用临时测试 Key，不需要数据库或模拟服务。

```powershell
$env:LEGATO_KEY_LOCAL = .\legato.exe keygen
.\legato.exe check -config .\examples\transcript.json -meter-model text
.\legato.exe check -config .\examples\messages.json -meter-model sample
```

两份配置都按 token 计量。第一份的 `cache_writes` 为 `unspecified`，无法证明写入量为零。第二份为 `separate`，需要单独的写入价格。请使用站点配置中的内部模型编号。详见[报告字段](operations.md#offline-measurement)和[要求明确零写入的示例](packages.md#require-explicit-zero-cache-writes)。

## 核对缓存写入分项

在工具包目录中使用 PowerShell，选择尚不存在的输出路径。重建[单一写入分项示例](packages.md#check-one-write-component)，再与随附包比对。

```powershell
$folder = '.\examples\packages\write-detail'
.\legato.exe pack -protocol "$folder\messages.json" -connector "$folder\local-messages.json" -out sample-writes.legato
if ($LASTEXITCODE -ne 0) { throw '打包失败' }
if ((Get-FileHash .\sample-writes.legato).Hash -ne (Get-FileHash "$folder\local-messages.legato").Hash) { throw '摘要不一致' }
```

这个示例要求五分钟写入量等于全部写入量，一小时写入量必须明确为零。分项只核对总数，不能重复计费。上游混合两种时长时不能使用这个包。[账户图片目录](account-v1.md#current-image-listings)是受管站点的另一项可选能力。

## 重建工具结果包

在工具包目录使用 PowerShell，选择尚不存在的输出路径。以下操作不需要密钥或数据库，也不会发送模型请求。

```powershell
$folder = '.\examples\packages\tool-results'
.\legato.exe pack -protocol "$folder\chat.json" -connector "$folder\local-chat.json" -out sample-chat.legato
if ($LASTEXITCODE -ne 0) { throw '打包失败' }
if ((Get-FileHash .\sample-chat.legato).Hash -ne (Get-FileHash "$folder\local-chat.legato").Hash) { throw '摘要不一致' }
```

两份文件的摘要应当一致。验证 Responses 时，将以上所有文件名里的 `chat` 换成 `responses`。调整站点前先核对[结果分块约束](packages.md#text-arrays-in-tool-results)。Responses 示例还要求[终账明确报告零缓存写入](packages.md#require-explicit-zero-cache-writes)。生成包不会发布新修订或授权工具执行。

## 核对自动调用模式

使用[自动模式示例包](packages.md#one-optional-function-mode)时，客户端只有在本轮提交已批准的工具定义后，才能带上 `"tool_choice":"auto"`。历史调用和结果不能代替本轮定义。回复可以是文本，也可以请求调用已声明的函数。网关本身不执行函数或客户端回调。

按[离线重建步骤](#重建工具结果包)操作，把目录改为 `examples/packages/automatic`，文件名使用 Responses 的两份 JSON。该配置的[计量规则](operations.md#offline-measurement)要求缓存写入量明确为零。

## 本机体验两轮续问

准备 v0.20.0 工具包、Python 3.10 或更高版本和一个**独立的 PostgreSQL 17 空测试库**。确认 59187 和 8080 端口空闲。示例会初始化 020 版数据库。v0.19.0 写入程序要求 019，升级后[不可原地降版](operations.md#upgrade-an-existing-site)。

在工具包目录打开 PowerShell，启动[合成上游](../engineering/fixture/continuation.go)。两轮请求期间保持这个进程运行。

```powershell
.\tools\legato-simulator.exe -continuation
```

在同一目录另开 PowerShell，启动[示例站点](../examples/continuation.json)并运行[客户端](../examples/continuation.py)。客户端只使用 Python 标准库。

```powershell
$dsn = Read-Host '临时空库的 PostgreSQL 连接串' -AsSecureString
$env:LEGATO_DATABASE_URL = [System.Net.NetworkCredential]::new('', $dsn).Password
$env:LEGATO_KEY_LOCAL = .\legato.exe keygen
$env:LEGATO_KEY_OTHER = .\legato.exe keygen
.\legato.exe check -config .\examples\continuation.json
if ($LASTEXITCODE -ne 0) { throw '配置检查未通过' }
$gateway = Start-Process .\legato.exe -ArgumentList 'serve','-config','examples/continuation.json' -PassThru -WindowStyle Hidden
try {
  curl.exe -fsS --retry 8 --retry-connrefused http://127.0.0.1:8080/readyz
  if ($LASTEXITCODE -ne 0 -or $gateway.HasExited) { throw '网关未就绪' }
  python -I -B .\examples\continuation.py
  if ($LASTEXITCODE -ne 0) { throw '续问核验未通过' }
  Invoke-RestMethod http://127.0.0.1:59187/receipts
  .\legato.exe balance -key developer
} finally {
  if (-not $gateway.HasExited) { Stop-Process -InputObject $gateway }
}
```

第一轮 JSON 回答 `saved`。客户端用网关请求号等待[归属核验](operations.md#response-reference-checks)，再用上游响应 ID 续问。换 Key 访问得到 403。原 Key 收到九个流事件和答案 `oak`。重复提交得到 409 和原回执。预期模拟器受理两次，每次扣 3 个测试额度，余额为 94。

模拟器只接受 `remember oak`、`remember elm` 和带有效上轮 ID 的 `recall`。每个新请求需要 `store: true`、`max_output_tokens: 4` 和新的幂等键。模拟器在内存中最多保留 256 条记录，每条十分钟。回到第一个窗口按 Ctrl+C，退出后这些记录即丢弃。重新试验请另用空库。本例不运行外部模型。[HTTPS 目标](operations.md#retained-context-on-https)需要独立审批。

## 由客户端带回历史消息

使用包含 [transcript.json](../examples/transcript.json) 且模拟器支持 `-transcript` 的 v0.20.0 工具包。v0.12.0 程序无法加载此包。准备 Python 3.10 或更高版本，另建一个 PostgreSQL 17 空测试库。先停止上一个示例，确认本机 59187 和 8080 端口空闲。

在工具包根目录打开 PowerShell，启动模拟器。

```powershell
.\tools\legato-simulator.exe -transcript
```

在同一目录另开 PowerShell，使用新测试库运行[标准库客户端](../examples/continuation.py)。

```powershell
$dsn = Read-Host '临时空库的 PostgreSQL 连接串' -AsSecureString
$env:LEGATO_DATABASE_URL = [System.Net.NetworkCredential]::new('', $dsn).Password
$env:LEGATO_KEY_LOCAL = .\legato.exe keygen
.\legato.exe check -config .\examples\transcript.json
if ($LASTEXITCODE -ne 0) { throw '配置检查未通过' }
$gateway = Start-Process .\legato.exe -ArgumentList 'serve','-config','examples/transcript.json' -PassThru -WindowStyle Hidden
try {
  curl.exe -fsS --retry 8 --retry-connrefused http://127.0.0.1:8080/readyz
  if ($LASTEXITCODE -ne 0 -or $gateway.HasExited) { throw '网关未就绪' }
  python -I -B .\examples\continuation.py --transcript
  if ($LASTEXITCODE -ne 0) { throw '续问核验未通过' }
  Invoke-RestMethod http://127.0.0.1:59187/receipts
  .\legato.exe balance -key developer
} finally {
  if (-not $gateway.HasExited) { Stop-Process -InputObject $gateway }
}
```

第一轮 JSON 返回 `oak`，第二轮九个流事件给出 `elm`，第三轮 JSON 再次返回 `oak`。每轮新请求使用新的幂等键。客户端用第二轮的原键和原请求重提两次，两次都返回 409，响应头 `X-Legato-Request-Id` 带回原请求号，不会重发答案。模拟器应只收到并受理三次。

每轮显式传入 `store: false`、`max_output_tokens: 4` 和已有对话。普通回包取 `output`，流式回包取终帧的 `response.output`。保留原消息编号，把完整列表追加到输入，再加入新问题。[存储式示例](#本机体验两轮续问)则使用 `previous_response_id`。这里的模拟器只保留计数，不调用模型或执行工具。

[1.13.0 协议包](packages.md#return-completed-text-messages)允许回填 16 条完整消息，每条文本最多 64 KiB，合计最多 512 KiB。模拟器只接受示例中的三轮固定对话。三轮合成输入计数分别为 3、5、7，各含 1 个缓存读取 token，每轮报告 1 个输出 token。站点输入上限为 7。每轮预留 11 个测试额度，分别扣 3、5、7，最终可用 85、冻结 0。对应的测试采购金额为 6、10、14。

回到模拟器窗口按 Ctrl+C 停止。再次试验请另用空库。

## 验证单张图片的生成与编辑

准备包含[图片示例](../examples/png.json)的 v0.20.0 工具包、Python 3.10 或更高版本和一个**全新的 PostgreSQL 17 空测试库**。程序会初始化 020。先停止其他示例，确认本机 8080 和 59189 端口空闲。在解压目录打开两个 PowerShell 窗口。在第一个窗口将 `LEGATO_DATABASE_URL` 指向临时测试库。用 `.\legato.exe keygen` 生成一枚临时 Key，两个窗口的 `LEGATO_KEY_LOCAL` 使用同一枚。不要使用真实客户的 Key。

在第一个窗口启动网关。

```powershell
.\legato.exe check -config .\examples\png.json
.\legato.exe serve -config .\examples\png.json
```

在另一个窗口执行 `python -I -B .\examples\verify_png.py`。[标准库客户端](../examples/verify_png.py)在本机启动临时模拟器，直接使用连接包里的同一张测试 PNG 作为编辑输入和固定回复，不访问图片服务，也不保存图片文件。

申请两张图片会被拒绝。生成和编辑使用同一个模型名与幂等键，各自形成一笔。通过两条别名重提，均应得到各自原请求号。模拟器共收到两次请求，分别测得一张 1536 × 1024 的图片。用 Ctrl+C 停止网关，在第一个窗口执行 `.\legato.exe balance -key developer`，应看到共消费 28 个测试点，可用 72、冻结 0。将两个请求号分别代入 `.\legato.exe trace -id ID`，每笔各有一次尝试，采购确认 21 个测试单位。

### 试用可选的单文件编辑

选用包含[表单站点](../examples/png-form.json)的工具包，另建空测试库并生成新的测试 Key。沿用上节的两个终端，将两处网关命令的配置名改成 `examples/png-form.json`。第二个终端使用已安装 `openai==2.53.0` 和 `httpx==0.28.1` 的隔离 Python 环境，执行 `python -I -B examples/verify_png.py --sdk-form`。

客户端用 JSON 提交一次生成，用单个命名 PNG 提交编辑，再换文件名和表单边界重提同一编辑。两种操作还会通过别名核对原请求号。回环模拟端只应收到两次请求，不需要外部图像服务。按[表单约定](packages.md#one-png-as-a-form)明确给出模型、提示、尺寸和标有 PNG 类型的文件元组，自行提供稳定的 `Idempotency-Key`。SDK 不会自动附加该请求头。原内联示例仍只使用标准库。

## 重提固定动作请求

使用包含 [action.json](../examples/action.json) 且模拟器支持 `-action` 的 v0.20.0 工具包。v0.13.0 程序无法加载此包。准备 Python 3.10 或更高版本和一个**独立的 PostgreSQL 17 空测试库**。先停止前面的示例，确认本机 59188 和 8080 端口空闲。全程无需外部账号或模型。

在工具包根目录打开 PowerShell，启动[合成上游](../engineering/fixture/action.go)。

```powershell
.\tools\legato-simulator.exe -action
```

在同一目录另开 PowerShell。[标准库客户端](../examples/action.py)通过网关 Key 发送 HTTP 请求，并调用本机运维命令 `legato trace` 核对采购金额。

```powershell
$dsn = Read-Host '临时空库的 PostgreSQL 连接串' -AsSecureString
$env:LEGATO_DATABASE_URL = [System.Net.NetworkCredential]::new('', $dsn).Password
$env:LEGATO_KEY_LOCAL = .\legato.exe keygen
.\legato.exe check -config .\examples\action.json
if ($LASTEXITCODE -ne 0) { throw '配置检查未通过' }
$gateway = Start-Process .\legato.exe -ArgumentList 'serve','-config','examples/action.json' -PassThru -WindowStyle Hidden
try {
  curl.exe -fsS --retry 8 --retry-connrefused http://127.0.0.1:8080/readyz
  if ($LASTEXITCODE -ne 0 -or $gateway.HasExited) { throw '网关未就绪' }
  python -I -B .\examples\action.py
  if ($LASTEXITCODE -ne 0) { throw '固定动作核验未通过' }
  Invoke-RestMethod http://127.0.0.1:59188/receipts
  .\legato.exe balance -key developer
} finally {
  if (-not $gateway.HasExited) { Stop-Process -InputObject $gateway }
}
```

[固定动作](packages.md#fixed-text-action-on-loopback)从路径确定模型。客户端把以下请求体发往 `POST /action`，得到 `pine`。使用同一幂等键和原请求体向 `POST /v1beta/models/shared:generateContent` 重提，返回 409，响应头 `X-Legato-Request-Id` 带回原请求号。沿用同一键却把上限改为 3，返回 409 且不带请求号。

```json
{"contents":[{"role":"user","parts":[{"text":"hello"}]}],"generationConfig":{"maxOutputTokens":4}}
```

模拟器应只收到并受理一次。回执记录普通输入 3、缓存读取 2、输出 2 个 token。交付后扣 14 个测试额度，可用 86、冻结 0，采购确认 21 个测试单位。

若要再发一笔独立的 Chat 请求，**另用空库重新演练**，在 Python 命令末尾加上 `--with-chat`。Chat 通过 `POST /v1/chat/completions` 接收以下请求体，模型名在正文中。客户端会检查把两种格式交叉提交时均返回 400，且不会发往上游。

```json
{"model":"shared","messages":[{"role":"user","content":"hello"}],"max_tokens":4}
```

即便公开名和幂等键相同，Chat 也会返回独立的请求号和答案 `ok`，另扣 3 个测试额度，采购为 0。合计两笔请求，可用 83，采购确认总计 21。模拟器仅接受这两种固定提示和上限。回到模拟器窗口按 Ctrl+C 停止。每次重做整套演练前请重新启动两个进程并使用新空库。

## 核对流式动作

使用包含 [action-stream.json](../examples/action-stream.json) 且客户端支持 `--stream` 的 v0.20.0 工具包。v0.14.0 程序无法加载此包。先停止前面的示例，另建一个独立的 PostgreSQL 17 空测试库。准备 Python 3.10 或更高版本，确认本机 59188 和 8080 端口空闲。

在工具包根目录打开 PowerShell，沿用同步示例的参数，重新启动[模拟器](../engineering/fixture/action_events.go)。

```powershell
.\tools\legato-simulator.exe -action
```

在同一目录另开 PowerShell，启动网关并运行[标准库客户端](../examples/action.py)。客户端还会调用本机运维命令核对各阶段的记录。

```powershell
$dsn = Read-Host '临时空库的 PostgreSQL 连接串' -AsSecureString
$env:LEGATO_DATABASE_URL = [System.Net.NetworkCredential]::new('', $dsn).Password
$env:LEGATO_KEY_LOCAL = .\legato.exe keygen
.\legato.exe check -config .\examples\action-stream.json
if ($LASTEXITCODE -ne 0) { throw '配置检查未通过' }
$gateway = Start-Process .\legato.exe -ArgumentList 'serve','-config','examples/action-stream.json' -PassThru -WindowStyle Hidden
try {
  curl.exe -fsS --retry 8 --retry-connrefused http://127.0.0.1:8080/readyz
  if ($LASTEXITCODE -ne 0 -or $gateway.HasExited) { throw '网关未就绪' }
  python -I -B .\examples\action.py --stream
  if ($LASTEXITCODE -ne 0) { throw '流式动作核验未通过' }
  Invoke-RestMethod http://127.0.0.1:59188/receipts
  .\legato.exe balance -key developer
} finally {
  if (-not $gateway.HasExited) { Stop-Process -InputObject $gateway }
}
```

请求体沿用[同步示例](#重提固定动作请求)。新站点的流式入口是 `POST /action-stream?alt=sse`。省略、重复或追加查询参数都会在受理前返回 400。[查询参数](packages.md#fixed-text-action-streams)由协议和连接器共同指定。

1. 模拟器先发 `pi`，最多等待 15 秒。客户端检查发送许可和未结账状态，再用原幂等键向 `POST /v1beta/models/shared:streamGenerateContent?alt=sse` 重提，预期返回 409 和原请求号。
2. 客户端直接通知本机模拟器继续，不向模拟器发送网关 Key。终帧包含 `ne`、`STOP` 和完整的四项计数，合起来的答案是 `pine`。输入 5 个 token，其中 2 个命中缓存，加上 2 个输出，共 7 个。回执分别记普通输入 3、缓存读取 2、输出 2。交付后扣 14 个测试额度，采购确认 21 个单位。
3. 完成后再次重提仍返回原请求号。模拟器应只收到并受理 1 次模型请求，控制信号不计入次数。余额为 86，冻结为 0。

要看中断结果，请换空库重新启动两个进程，并在 `--stream` 后加上 `--interrupt`。模拟器发出 `pi` 后中断，客户端收到 `stream_interrupted`。上游执行结果未知，两次重提后仍只有 1 次实际发送。此时客户暂冻 28、未扣款，采购上限 40 仍待核，连接器已停发。不要更换幂等键重发来补齐正文。

回到模拟器窗口按 Ctrl+C 停止。[原同步与 Chat 示例](#重提固定动作请求)仍使用 `action.json` 和原来的参数。

## 体验管理端和用户端

如已准备本地 PostgreSQL 测试库，请先试[本地策略工作台](studio.zh-CN.md)。工具包附带两套页面、临时授权和模拟请求。以下手动启动网关的步骤可以单独完成。

## 启动模拟上游和网关

请配套使用同一发行版的程序、站点文件和归档。旧程序无法加载 Beta 1.1.2。已有站点切换前，请先[核对新版响应守卫并重新批准配置](operations.md#upgrade-response-guards)。

准备一个独立的空数据库。数据库用户需要建表和创建 `legato` 模式的权限。请在本地设置连接串，避免把密码写进配置包或命令历史。下面用交互方式读取连接串，格式示例为 `postgresql://USER:PASSWORD@127.0.0.1:5432/legato?sslmode=disable`。关闭数据库 TLS 仅用于本机隔离演示。

```powershell
$dsn = Read-Host 'PostgreSQL 连接串' -AsSecureString
$env:LEGATO_DATABASE_URL = [System.Net.NetworkCredential]::new('', $dsn).Password
$env:LEGATO_KEY_ONE = .\legato.exe keygen
$env:LEGATO_KEY_TWO = .\legato.exe keygen
$env:LEGATO_KEY_BRIDGE = .\legato.exe keygen
$env:LEGATO_UPSTREAM_ALPHA = .\legato.exe keygen
$env:LEGATO_UPSTREAM_BETA = .\legato.exe keygen
.\legato.exe check -config .\examples\fixture.json
$peer = Start-Process -FilePath .\tools\legato-simulator.exe -WindowStyle Hidden -PassThru
$gateway = Start-Process -FilePath .\legato.exe -ArgumentList 'serve','-config','examples/fixture.json' -WindowStyle Hidden -PassThru
```

首次启动会初始化数据库并批准这套配置。继续使用同一个 PowerShell 窗口。重启需要相同的密钥，重新生成密钥属于配置变更，需要重新批准。用 `Invoke-RestMethod http://127.0.0.1:8080/readyz` 检查服务，成功时返回空正文。

## 观察拒绝换路和重复请求

```powershell
$api = 'http://127.0.0.1:8080'
$headers = @{Authorization = "Bearer $env:LEGATO_KEY_ONE"; 'Idempotency-Key' = 'sample-1'}
$body = '{"model":"sample","messages":[{"role":"user","content":"decline"}],"max_tokens":4}'
$response = Invoke-WebRequest -UseBasicParsing -Uri "$api/v1/chat/completions" -Method Post -Headers $headers -ContentType 'application/json' -Body $body
$id = [string]$response.Headers['X-Legato-Request-Id']
$response.Content
Invoke-RestMethod http://127.0.0.1:59187/receipts
Invoke-RestMethod "$api/_legato/requests/$id" -Headers $headers
.\legato.exe trace -id $id
.\legato.exe balance -key one
```

全新数据库里，模拟上游收到 2 次请求，实际受理 1 次。钱包起始 100，冻结 10，写出后扣 8、释放 2，最后可用 92、冻结 0。结算在后台完成，若状态仍为 `open`，可稍后再查一次。

重复执行上面的 POST 会得到 HTTP 409，回到同一请求号。PowerShell 会将 409 显示为异常。再次查看 `/receipts`，上游计数应保持不变。网关不保存完整回答，不会为了重放回答再调一次模型。

## 只为一把 Key 关闭重试

```powershell
$config = '.\examples\fixture.json'
.\legato.exe replay -config $config -id $id -policy once
$rev = (.\legato.exe head -config $config | ConvertFrom-Json).revision
.\legato.exe bind -config $config -expect $rev -key one -policy once
$headers['Idempotency-Key'] = 'sample-2'
try {
  Invoke-WebRequest -UseBasicParsing -Uri "$api/v1/chat/completions" -Method Post -Headers $headers -ContentType 'application/json' -Body $body
} catch {
  if ([int]$_.Exception.Response.StatusCode -ne 502) { throw }
}
$rev = (.\legato.exe head -config $config | ConvertFrom-Json).revision
.\legato.exe bind -config $config -expect $rev -key one -policy session
.\legato.exe export -key one | Set-Content -Encoding utf8 .\movements.csv
```

第一次 `bind` 后，新的 `sample-2` 请求会在首个上游拒绝时停止，返回 502。另一把 Key 的行为不变。第二次 `bind` 恢复原策略，版本号继续递增。演示结束后可用 `Stop-Process -Id $gateway.Id,$peer.Id` 停掉这两个临时进程。

## 接本地真实模型

另用一个独立空库，指向已获授权、支持相应文本协议的本地推理服务。[local.json](../examples/local.json) 使用 `127.0.0.1:59188` 和上游模型别名 `local-demo`。例如，已有本地模型时可运行 `llama-server -m 模型文件路径 --host 127.0.0.1 --port 59188 -a local-demo`。权重和推理服务需要自行准备。

```powershell
$dsn = Read-Host '另一个空库的连接串' -AsSecureString
$env:LEGATO_DATABASE_URL = [System.Net.NetworkCredential]::new('', $dsn).Password
$env:LEGATO_KEY_LOCAL = .\legato.exe keygen
$localGateway = Start-Process -FilePath .\legato.exe -ArgumentList 'serve','-config','examples/local.json' -WindowStyle Hidden -PassThru
```

确认 `/readyz` 正常后执行以下命令。

```powershell
$headers = @{Authorization = "Bearer $env:LEGATO_KEY_LOCAL"}
$body = '{"model":"text","input":"Say hello.","max_output_tokens":32}'
Invoke-RestMethod 'http://127.0.0.1:8080/v1/responses' -Method Post -ContentType 'application/json' -Headers $headers -Body $body
Stop-Process -Id $localGateway.Id
```

预置包只覆盖两类文本请求的受限子集。`/v1/chat/completions` 使用公开模型名 `chat`，`/v1/responses` 使用 `text`，两者均可设置 `stream: true`。上游返回的模型名、完成信号和计量字段需要与包声明一致。若缺失或冲突，请先查回执，复核连接后再批准新版本。详见[支持范围和验证方法](verification.md)。

## 离线核对一轮工具调用

可选的 [Chat 1.8.0 站点](../examples/chat-turns.json) 使用公开模型名 `grove`，测试单价为零，每笔只允许一次尝试。在新的 PowerShell 窗口执行以下命令，只核对配置，不连接数据库或上游。

```powershell
$env:LEGATO_KEY_LOCAL = .\legato.exe keygen
.\legato.exe check -config .\examples\chat-turns.json
```

预期结果为一个模型、一把 Key 和一个目标。已安装 Go 1.27.5 时，在源码根目录运行 `go test -count=1 -run '^TestChatTurnsExample$' ./internal/gateway`，即可用同一份配置离线核对 JSON 和 SSE 回复。

要启动独立试验，请另用空库，并在 `127.0.0.1:59188` 准备支持此协议的上游，模型名设为 `native`。启动网关时将上节的 `local.json` 换成 `chat-turns.json`。按示例回填[两次调用及其结果](packages.md#grouped-function-history)，再[单独声明本轮允许的函数](packages.md#grouped-history-with-new-calls)。输出上限用 `max_tokens` 或 `max_completion_tokens`，重提时保持原写法。随包模拟器使用另一套协议。详见[验证范围](verification.md#chat-tool-turns)。

## 本机核对查询回包

每个测试站点选择一份示例。三份示例都只接受一条同步 JSON 查询。可对照[请求和应答示例](packages.md#single-command-text-lookups)核对字段。

| 协议和连接器版本 | 可选消息 | 客户端收到的内容 |
| --- | --- | --- |
| [1.0.0](../examples/lookup.json) | 不支持 | 完整回包 |
| [1.1.0](../examples/context-query.json) | 一段文本，须同时提供固定设置 | 完整回包 |
| [1.2.0](../examples/answer.json) | 与 1.1.0 相同 | 正文和非空引用列表 |

1.2.0 示例只改变客户端看到的内容。三份示例都要求上游返回原生模型名、完成状态和明确的一次调用计数。缺少用量的上游无法使用这套协议。引用条数不能证明调用次数。

在含[查询示例](../examples/answer.json)的源码目录中，使用 Go 1.27.5 和[隔离的 PostgreSQL 测试库](../CONTRIBUTING.md#local-checks)。在仓库根目录执行以下命令，确认各项通过且没有跳过。

```powershell
go test -count=1 -v -run '^TestLookupAnswer' ./internal/gateway
```

测试会启动临时回环上游。[查询协议](packages.md#project-a-verified-lookup-answer)只向客户端返回正文和非空引用列表。成功回执仍记录一次调用、3 个测试单位的采购金额和 7 个测试单位的客户扣款。上游缺少明确计量时，网关会拒绝交付。随附的 Chat 模拟器不提供这条查询路径。

`TestLookupAnswerRepublish` 在同一数据库内连续批准四次。协议和连接器从 1.1.0 一起升至 1.2.0，回到 1.1.0 后再升至 1.2.0。预期合计四笔采购，重提历史请求仍返回原请求号。
