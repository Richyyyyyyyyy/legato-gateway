# Legato web clients

[Project overview](../README.md) · [Control API](../docs/control.openapi.json) · [Contributor checks](../CONTRIBUTING.md#local-checks)

The [local Studio](../docs/studio.md) exercises both sites with synthetic history and a disposable database. In Linux CI, [the toolkit check](../engineering/studio-smoke.sh) passes a private launch banner to [a browser test](verify-studio.ts) and verifies a Key exception, a node preview, a group change and rollback on the extracted release. Keep the launch output private.

The two Chinese-language Vue clients are independent static sites. Each uses a same-origin control endpoint. The Go binary has no dependency on a web build.

| Source   | Build command      | Publish only  | Audience              |
| -------- | ------------------ | ------------- | --------------------- |
| `admin/` | `pnpm build:admin` | `admin/dist/` | Platform operators    |
| `user/`  | `pnpm build:user`  | `user/dist/`  | Authorized Key owners |

Run these commands in this directory with Node.js 22.14 or later on a supported major and the pnpm version in [package.json](package.json).

```sh
pnpm install --frozen-lockfile --ignore-scripts
pnpm check
pnpm exec playwright install chromium --only-shell
pnpm test
```

`pnpm check` compares generated API types, lints and type-checks the source and builds both sites. After an intentional OpenAPI change, run `pnpm generate` and review [the generated diff](shared/sdk/control.d.ts) along with the clients. The framework-independent [SDK](shared/sdk/client.ts) owns the authenticated transport. [Shared presentation code](shared/) owns formatting, request status, history charts and binding confirmation. Keep routing and monetary decisions on the server.

## Hosting

Serve the two distributions at the root of separate HTTPS origins. Register their distinct hosts with the control service. Forward only `/control/v1/` to that listener on each origin. Preserve the registered Host, Authorization and browser Origin. Keep the inference endpoint separate. Disable caching and request-body logging for the control API. Revalidate each `index.html` and cache hashed assets by their names. Keep the license files with the assets. To undo a UI deployment, switch that site's root back to its previous compatible distribution.

Use a site-issued management bearer credential for the displayed audience. It lives in page memory until logout, reload or session expiry. Neither site embeds a credential or uses an inference Key for login. The service must independently validate the host, audience, current grants, release and operation on every request.

The development commands `pnpm dev:admin` and `pnpm dev:user` start Vite with no upstream or sample data. A local reverse proxy can provide the same origin arrangement as production. Never publish a development server or the entire source directory.

## What changes

- Both sites show verified image counts separately from token and call quantities. The receipt shows the measured PNG width and height in pixels. A verified image can have interrupted delivery. Check the delivery and settlement fields before interpreting a charge. In the administrator model catalog, image limits refer to UTF-8 prompt bytes and output images.

- Operators inspect requests, actual attempts, delivery, verified usage, settlement, connections and model grants. The request chart counts logical requests. A recorded write cannot prove client receipt. Missing evidence and unposted credits remain distinct from zero.
- In 策略与范围, open 查看与试跑 on a library entry. It starts one synthetic preview, or a historical comparison if opened from a request. The backend evaluates the sample. The selected row shows the hit. Earlier rows explain why they failed to match and later rows are skipped. A hypothetical successor requires a verified pre-execution refusal and the host's checks. An uncertain outcome never authorizes resending.
- Node editing is an administrator experiment. 节点编排, 表单 and 高级 JSON edit one ordered document. In the node view, click a condition to move or remove its branch or add one before it. Click the choice and switch nodes to edit their parameters. The host retains authorization, budget, send and settlement checks. The editor does not support arbitrary connections, cycles, scripts or moving the fixed guards. See [ranking](../docs/ranking.md) for load, weights and supported combinations.
- A saved draft is versioned. A preview or draft does not change a live binding. An operator with approval permission can approve a tested document as an immutable library entry. A separate publication with binding permission chooses the actual scope. A scope change affects only new requests. Existing requests keep their snapshot.
- 应用策略 defaults to one Key. 高级范围 also offers multiple Keys, the site default and, when configured by the site, a group. Key overrides take precedence, followed by groups, the site default and the original configuration. 生效范围 shows each source and lets an operator restore inheritance. No identity is inferred from group membership.
- Review the impact list before confirming. It distinguishes changes, retained overrides, unchanged entries and conflicts. A conflict blocks the entire batch. After a stale revision, reread the current settings. If confirmation is lost, check history before repeating a write. To undo a publication, use 发布记录, open its rollback, verify the current impact and confirm a new revision with a reason.
- Owners can inspect their own Keys, models, usage and request statuses. They may select another authorized preset only for a standalone Key with binding permission. Delegated Keys are read-only in the user portal.

## Browser evidence

The [browser suite](tests/console.spec.ts) compares two paths for disabling a second attempt on ordinary requests. Start on the example policy with the non-tool branch closed in the form. The counts cover UI controls from the default node view through preview, after opening the policy. They measure scripted steps only.

| View  | Steps | Controls used                                                                               |
| ----- | ----- | ------------------------------------------------------------------------------------------- |
| Nodes | 4     | Select the second 安全切换 node, choose 停止，不再发送, confirm 完成编辑 and run 试跑并比较 |
| Form  | 4     | Select 表单, expand 其余请求, choose 停止，不再发送 and run 试跑并比较                      |

Both paths must send the same rule with one attempt and no distinct-domain flag, with zero writes. A separate case reads a weighted rule through all three views and changes a fractional weight. These checks do not establish that either view is easier for first-time users.

`pnpm test` uses the two existing builds on separate loopback ports 4780 and 4781. The [Playwright fixture](tests/fixture.ts) intercepts requests in the test browser only. The suite writes synthetic screenshots to `test-results/screens/`. It exercises mobile and desktop layouts, selected automated accessibility rules, audience mismatches, unknown outcomes, policy editing, conditional publication, rollback and user preset scope. It does not verify a running Go service.

For a separate read-only check of an isolated Go listener, build both clients first. Supply four temporary environment variables through the test harness, then run `pnpm smoke`.

| Variable                    | Value                                                                  |
| --------------------------- | ---------------------------------------------------------------------- |
| `LEGATO_SMOKE_ADMIN_ORIGIN` | A registered test origin such as `http://admin.localhost:9080`         |
| `LEGATO_SMOKE_USER_ORIGIN`  | A distinct registered test origin such as `http://user.localhost:9080` |
| `LEGATO_SMOKE_ADMIN_TOKEN`  | Ephemeral operator credential                                          |
| `LEGATO_SMOKE_USER_TOKEN`   | Ephemeral Key owner credential                                         |

With the [synthetic control example](../docs/control.md#try-the-two-audiences), `pnpm smoke --preview` also opens an existing policy, verifies the browser's same-origin header and sends one non-executing preview with output limit 4. The regular smoke run uses GETs only.

The smoke script accepts only 127.0.0.1, localhost and subdomains of localhost. It serves the built static files inside the browser test. All control GETs use the actual origin and the listener's own authentication. It performs no writes, records no traces or screenshots and does not test the deployment proxy. Keep debugging disabled and use synthetic accounts only. The default browser suite needs none of these variables.
