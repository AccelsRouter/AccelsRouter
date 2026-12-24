---
trigger: model_decision
description: "Read before planning or implementing changes, syncing upstream, adding or updating channels or plugins, or pushing or releasing branches and tags. Consult FORK_SYNC.md for custom changes."
---

# Fork Governance, Release Pipeline & Unified Channel Protocol Rules

本项目是基于开源 `QuantumNous/new-api` 长期演进的定制化 AI API 中转网关。本文件定义开发、同步和发布规则。[FORK_SYNC.md](../../FORK_SYNC.md) 记录实际操作流程、冲突热点和定制改动。

---

## 1. 分支模型与发布流水线（Git & CI/CD）

- **`main`（只读镜像分支）**：严格镜像 `upstream/main`，**严禁**向 `main` 直接提交任何定制代码，仅在同步上游时执行 `git merge --ff-only upstream/main` 并推送 `origin/main`。
- **`dev`（日常开发与测试环境分支）**：
  - 新功能/修复从 `dev` 切出独立分支（`feat/<name>`、`fix/<name>` 或 `sync/<version>`），验证通过后合入 `dev`。
  - **推送 `origin/dev` 会自动触发 `dev` 环境部署**；未通过本地编译与回归测试的代码严禁推送到 `origin/dev`。
- **`prd`（生产环境分支）**：
  - **禁止直接在 `prd` 上修改代码**，只能从已验证的 `dev` 分支合并（先同步 `origin/prd`，再执行 `git merge --no-ff dev`）。
  - **合并 `prd` 并推送附注标签 `prd-v<N>`（`git tag -a prd-v<N> -m "..."`）会触发生产环境更新**；未经用户明确指令，AI 严禁推送 `prd` 或创建/推送 `prd-v*` tag。
- **提交规范**：所有本项目定制提交的 commit message 必须以 `[custom]` 开头；严禁对共享分支执行 `git rebase`、`git reset --hard` 或 `git push --force`。

---

## 2. 最小化上游冲突原则（Fork Isolation）

1. **优先新建独立文件**：
   - 定制后端逻辑一律放在 `custom_*` 或独立业务命名的文件中（如 `controller/custom_*.go`、`model/custom_*.go`、`service/custom_*.go`）。
   - 新接入第三方异步/混合供应商优先封装为独立插件 `plugins/tasks/<vendor>/plugin.js`（Type-61 插件渠道），避免侵入 `relay/channel/` 核心适配器。
   - 定制前端 UI 优先落在仓库根目录的 `aurora/` 主题目录（与上游 `web/` 解耦）。
2. **加法不减法（最小触点注入）**：
   - 必须触碰上游既有文件时（如 `router/`、`model/main.go`、`main.go`、`controller/ratio_sync.go`、`plugins/builtin_plugins_test.go`），只在列表/函数末尾做单行注册或最小钩子调用，并标注 `// Fork:` 注释。
   - **严禁**重命名上游文件、无故重构上游代码、调整上游既有分支顺序、修改上游既有函数签名或 struct 既有字段名、类型、标签。
   - 改动台账第 5 节列出的冲突热点时，应说明是追加还是修改既有逻辑。修改既有逻辑须先由人工确认，并遵守上面的改动限制。
   - 定制标识符、配置键、Redis 键和后端翻译键统一使用 `custom` 或业务领域前缀，避免硬编码公司/内部代号，也避免与上游命名冲突。
3. **台账同步更新**：
   - 每次新增、修改或下线定制功能，必须同步更新 `FORK_SYNC.md` 第 6 节「定制改动清单」，记录功能行为、涉及文件与上游文件触点。

---

## 3. 上游同步与防丢失守则（Zero Custom Regression）

在执行 `upstream/main` 同步或修改公共模块前，AI 必须：
1. **先核对触点**：用 `FORK_SYNC.md` 第 5、6 节识别涉及的 `// Fork:` 标记段与共享插件等价约束。
2. **双边保留合并**：遇到冲突时严禁整文件盲目采取 `--theirs` 或 `--ours` 覆盖；必须逐处核对并完整保留所有 `// Fork:` 钩子、路由注册、`AutoMigrate` 表项、访问令牌权限规则、内置插件清单、共享模型等价逻辑及 `aurora` 主题挂载点。
3. **同步后必做校验**：
   - 检查合并差异确认没有误删 `custom_*` 调用点、插件注册或 `// Fork:` 分支；
   - 按 [AGENTS.md](../../AGENTS.md#backend-rules) 验证受影响的独立 Go 模块。
   - 合入并推送 `origin/dev` 前，通过根目录 `go build ./...`、全量 `go test ./...`（包含计费、对账、插件路由和分销商/组织回归），以及对应前端校验（`aurora/` 执行 `bun run build:check` 与相关 `bun test`）。

---

## 4. 全渠道统一请求规范（Unified Client Protocol）

**核心原则：客户端面向本网关的调用方式必须跨渠道完全一致，绝不因底层渠道/供应商切换而改变客户端协议。**

1. **统一标准入口**：所有新接入渠道（无论标准适配器还是 Type-61 插件）必须对齐网关标准协议：
   - 对话 / 推理：`/v1/chat/completions`、`/v1/responses`、`/v1/messages`、`/v1beta/models/{model}:generateContent`
   - 视频生成 / 超分：`/v1/videos`（创建 `POST /v1/videos`、查询 `GET /v1/videos/{id}`、下载 `GET /v1/videos/{id}/content`，即 `openai_video` 协议）
   - 图像生成 / 编辑：`/v1/images/generations`、`/v1/images/edits`（`openai_image` 协议）
   - 异步 / 多模态扩展：`/v1/responses`（`openai_responses` 协议）
2. **内部屏蔽上游差异**：
   - 上游特有的 URL 结构（如 `/vendors/...`）、模型名前缀（如 `mtree/`）、特殊鉴权头、请求包裹层（如 `input.payload`）以及异步状态枚举差异，**必须在插件或渠道转换层内部消化**，不得要求客户端改传私有格式。
   - 多渠道提供同一模型时，统一协议下的入参字段、默认值、预扣与结算语义、状态流转和返回结构必须保持一致，确保渠道负载均衡与故障转移对调用方无感。
   - 若同时保留厂商原生路径，仅作为可选兼容入口，且不得与现有路由树或其他插件模型名冲突；主推文档与测试集合一律以标准协议为准。
3. **配套闭环**：新渠道接入需同步评估并补齐模型展示（含混合插件的 `relay` 模型）、厂商归属规则（`model/custom_vendor_rules.go`）、定价同步/目录以及渠道进价与账单对账支持。
