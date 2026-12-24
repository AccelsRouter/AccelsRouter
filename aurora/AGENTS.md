# Aurora 定制控制台开发约定

本文件适用于 `aurora/`。Aurora 是独立构建的定制主题，不是 `web/` 的别名。通用约束见[根 AGENTS.md](../AGENTS.md)；改动定制功能前，按 [fork 规则](../.agents/rules/fork-and-channel.md) 核对 [FORK_SYNC.md](../FORK_SYNC.md) 第 5、6 节。上游前端改动按需移植，不要整目录覆盖。品牌定制仍须保留根规则要求的页脚署名、版权和源码链接。

## 开发与验证

以下命令均在 `aurora/` 执行，以 [package.json](package.json) 和 `bun.lock` 为准。不要用 `web/` 的检查结果代替 Aurora 的结果。

| 任务 | 命令 |
| --- | --- |
| 安装锁定依赖、启动开发服务 | `bun install --frozen-lockfile`，然后 `bun run dev` |
| 检查 TS/TSX | `bun run typecheck`（`tsc -b`） |
| 检查代码与格式 | `bun run lint`（ESLint）；`bun run format:check`（Prettier，只读） |
| 跑单个回归文件 | 例如 `bun test ./src/lib/wholesale-ratio.test.ts`；改其他功能时换成对应测试文件 |
| 验证生产产物 | `bun run build:check`（先类型检查，再用 Rsbuild 输出 `dist/`） |

- Aurora 已有使用 `node:test` 的测试文件，可由 Bun 运行；目前没有 `test` 包脚本。改行为时扩充就近的回归用例，报告实际跑过的命令。仅跑类型检查不能代替测试；无需为了普通修复引入 Vitest 或 E2E 框架。
- 开发代理默认指向 `http://localhost:3000`，可用 `VITE_REACT_APP_SERVER_URL` 覆盖；代理路径见 [rsbuild.config.ts](rsbuild.config.ts)。`VITE_` 变量对客户端可见，不放密钥。

## 文案与数值

- 界面只提供英文 `en` 和繁体中文 `zhTW`，回退为英文。[运行时配置](src/i18n/config.ts)决定启用哪些语言，不以 `locales/` 的文件数量为准。
- 新文案以英文原句为键，在组件中用 `t('English source text')`。键值放在语言文件的 `translation` 对象内，不放在 JSON 顶层。先更新 `src/i18n/locales/en.json` 和简体翻译源 `zh.json`，再运行 `bun run i18n:zhtw` 生成 `zh-TW.json`；不要只改生成文件。核对插值占位符和实际差异。`zh.json` 虽不出现在选择器里，却是生成输入，不能删除。`bun run i18n:sync` 会改写多份资源，不是只读检查。
- 普通数字复用 `@/lib/format`；金额、额度沿用 `@/lib/currency` 或原业务的换算函数，保留精度与单位。把界面语言传给 `Intl` 或格式化函数前，用 `@/i18n/languages` 的 `toIntlLocale()` 转换，例如 `zhTW` → `zh-TW`。

## 组件、导航与权限

- 改 UI 前按根规则查阅 [web 组件复用约定](../web/AGENTS.md) 和 [shadcn-ui 指南](../.agents/skills/shadcn-ui/SKILL.md)，再在 **Aurora 自己的** `src/components/`、`src/hooks/` 和对应 feature 查实现与调用点。确认、复制和表格优先用现有 `confirm-dialog`、`copy-button`、`data-table`，不要因为 `web/` 存在同名组件就新增跨主题依赖。
- 路由定义在 `src/routes/`，不要手改 `src/routeTree.gen.ts`。改管理员或分销商入口时，同时核对 `src/hooks/use-sidebar-data.ts`、对应的导航配置和深链参数；验证旧链接可打开，且只有目标菜单项高亮。
- 同一登录人可能同时拥有个人、组织或分销商身份。列表查询、分页、导出和操作都要使用当前身份及组织范围；切换身份时不沿用上一身份的数据。前端隐藏菜单不能替代服务端授权。
- 分销业务的角色边界见[产品规则](../docs/distribution/secondary-distributor-prd.md)和[角色界面](../docs/distribution/secondary-distributor-ui.md)。涉及钱包、报价或结算时，区分个人余额与经营钱包、预付与直付、客户售价与分销进价。展示采用接口对应字段，不用当前折扣反推历史成交价；若同时改后端计费，先读[计费规则](../.agents/rules/billing.md)。
