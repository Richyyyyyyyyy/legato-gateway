# Local policy studio

[简体中文](studio.zh-CN.md) · [Management API](control.md) · [Example site](../examples/fixture.json)

Use two browser tabs to see why a request switched targets, change one Key and try a group rollout. The Chinese-language clients use the real Legato management API and disposable PostgreSQL state. Studio runs separately from the gateway. Its only upstream is a short-lived synthetic peer on loopback.

## Start the toolkit

Use a verified archive or a trusted local build. Hashed asset names do not prove provenance. Keep terminal output private because it includes both temporary tokens.

Run from the **extracted toolkit root** in a private terminal. Keep the supplied `examples/` and both `web/*/dist/` directories in place. The server executable alone does not include Studio.

Use a dedicated local PostgreSQL 17 test instance, a role with `CREATEDB` and an existing maintenance database named `test_` followed by letters, digits or underscores. A sample URL is `postgresql://studio@127.0.0.1:5432/test_lab?sslmode=disable`. If authentication requires a password, include it URL-encoded after the role and a colon in the private prompt. Only `127.0.0.1` is accepted. The port defaults to 5432. The only optional query is `sslmode=disable`. Studio uses plain loopback TCP, ignores `PG*` settings and never uses `LEGATO_DATABASE_URL`.

In Bash, enter the test URL at the hidden prompt.

```bash
read -rsp 'Local test database URL > ' LEGATO_LAB_DATABASE_URL
echo
export LEGATO_LAB_DATABASE_URL
./tools/legato-studio
unset LEGATO_LAB_DATABASE_URL
```

In PowerShell 7.1 or later, use these commands.

```powershell
$env:LEGATO_LAB_DATABASE_URL = Read-Host 'Local test database URL' -MaskInput
try { .\tools\legato-studio.exe } finally { Remove-Item Env:LEGATO_LAB_DATABASE_URL }
```

Open both printed URLs manually. Paste only the **Admin token** into `admin.localhost` and the **User token** into `user.localhost`. Use the printed port and hostnames exactly. If a page cannot connect, use a browser that resolves both names to loopback and bypass any proxy for them. Keep tokens out of URLs, logs and screenshots. Reloading a page requires signing in again.

## Inspect shared resources

Open **连接与模型** and choose **展开核对** in the administrator site. **模型别名** maps the caller name `studio-text` to the internal model `sample`. **共享钱包** lists `one` and `two` once under `shared-credit`. Their policy group is a separate setting. **共享池** shows the unconfirmed attempt occupying the one shared upstream slot. The unresolved count is part of the held count.

In the owner site, **我的 Key** shows the caller name and does not reveal the other Key or the shared balance. The sample history uses a synthetic, in-memory request path. The Studio listener accepts no model traffic and cannot clear real capacity.

## Try one exception and a group change

1. In the administrator's **请求诊断**, find both requests for Key `one` by status. **已完成** succeeded on `b` after `a` explicitly declined before execution. **待核实** stopped on `a` with an unknown outcome. In both requests `c` has higher priority and a lower maximum cost. It is outside the authorized region and receives no request. The successful write uses an in-memory recorder. The hold for the unknown result expires after 60 seconds. Refresh to see settlement.
2. In **策略与范围**, open **查看与试跑** on **优先沿用会话，工具仅一次** (`session`). Compare ordinary text and tool requests with model `sample` and output limit `4`. A preview makes no upstream call. Editing and approving a new policy leaves bindings unchanged until publication.
3. In the user tab, open **我的 Key**. Select `once` for `one` and confirm. This preset uses priority and permits one attempt. The original `session` prefers affinity and can switch once for plain text after a verified refusal. The owner sees only `one`. Switching back to the original preset still leaves a Key override. An administrator must clear it to restore inheritance.
4. Click the administrator console's **刷新** button. Under **策略与范围**, choose **应用策略** on **采购上限较低，仅一次** (`economy`). Open **高级范围（实验）**, choose **按分组**, select **Lab pair** and click **查看影响**. Verify that `two` changes and `one` keeps its override. Confirm with a synthetic reason.
5. In **发布记录**, review the impact of rolling back that group change and confirm. A new revision restores the previous group setting. The Key override and original request evidence remain intact. Studio exposes no inference endpoint.

## Stop or reset

Press Ctrl+C or let the 30-minute session expire. Studio builds the schema in a new `test_studio_…` database from `template0`. Before cleanup it checks the database OID and the identity of its temporary grant file. A mismatch stops cleanup of that object and requires inspection. Use a dedicated test instance and private temporary directory. Avoid concurrent renames, recreation or replacement, as checking identity and removing the object are separate actions. The maintenance database receives no schema or application data. A forced kill or database interruption can leave a database behind. Verify its exact name against the session output and check that the process has stopped before manual cleanup. Restart for fresh data and tokens.

## Build from source

With Go 1.27.5 and the Node.js and pnpm versions specified in `web/package.json`, run these commands from the checkout root. Use an `.exe` suffix for the Windows output. The Go build is independent of the web builds.

```sh
go build -o tools/legato-studio ./engineering/cmd/studio
cd web
pnpm install --frozen-lockfile --ignore-scripts
pnpm build:admin
pnpm build:user
cd ..
```

Then follow the toolkit instructions above. Use `go test -race ./engineering/cmd/studio` for the launcher checks. Its PostgreSQL test needs a compatible `LEGATO_TEST_DATABASE_URL`. It creates small test clients and runs without Node.js.
