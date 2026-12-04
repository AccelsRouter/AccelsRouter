# Fork 同步与定制开发指南（w-newapi）

本仓库是 [QuantumNous/new-api](https://github.com/QuantumNous/new-api) 的 fork，承载 WSPN 的定制化改动（部署配置、支付渠道定制、品牌相关 UI 等）。

本文档定义如何**长期既同步上游更新，又保持定制功能不被冲掉**。所有提交（人工或 AI）必须遵守。

---

## 1. 分支模型

```
upstream/main        QuantumNous/new-api 官方主分支（只读）
        │
        ▼
origin/main          本 fork 的 main 分支（=upstream/main 的镜像，定期 fast-forward）
        │
        ▼
origin/w             长期开发主线，所有定制改动的归集分支（生产环境部署源）
        │
        ▼
feature/<name>       单次功能分支，从 w 切出，开发完 squash merge 回 w
```

**关键纪律**：

- `main` 分支**永远不接受直接提交**，只能从 `upstream/main` fast-forward 合并；
- 所有定制改动只进 `w` 分支或其衍生 feature 分支；
- 生产部署始终从 `w` 分支构建。

---

## 2. 一次性初始化

新克隆仓库或新成员加入时执行：

```bash
git remote add upstream https://github.com/QuantumNous/new-api.git
git fetch upstream
git fetch origin

# 确认 main 跟踪 upstream
git checkout main
git reset --hard upstream/main   # 仅首次校准
git push origin main
```

---

## 3. 例行同步上游（建议每周一次或上游发版后）

```bash
# 1) 拉取上游最新
git fetch upstream
git checkout main
git merge upstream/main --ff-only
git push origin main

# 2) 把 main 合到 w
git checkout w
git pull
git merge main
#    ↑ 如果有冲突，按第 5 节"冲突热点"处理；解完冲突 commit

# 3) 跑一次本地构建+冒烟
go build ./...
cd web/default && bun install && bun run build && cd ../..
go test ./...

# 4) 推送
git push origin w
```

**禁止使用 `git rebase upstream/main`**——会重写 `w` 分支的提交历史，让团队成员的 PR / CI 部署链路全部断裂。

---

## 4. 代码组织铁律（**最关键的一章**）

定制改动必须遵守以下规则。新写代码或合并 PR 时违反任一条 = 拒绝合入 `w`。

### 4.1 加法不减法

| 允许 | 禁止 |
|---|---|
| 新建文件 | 改名上游既有文件 |
| 在既有文件**末尾**追加 if/case/路由 | 修改上游既有 if/case 的内部逻辑 |
| 在 init/register 函数末尾追加注册 | 重新排序上游既有注册顺序 |
| 加新字段到 struct 末尾 | 修改既有字段名/类型/标签 |
| 加新方法到既有类型 | 修改既有方法签名 |

**示例（合规）：**

```go
// model/option.go 末尾追加
optionMap["WCheckoutEnabled"] = "false"
optionMap["WCheckoutSandbox"] = "true"
// ...
```

**示例（违规）：**

```go
// 改了上游 if 分支顺序，会跟上游后续修改产生冲突
if isStripeEnabled() { ... }
- if isWaffoEnabled() { ... }
+ if isWCheckoutEnabled() { ... }   // ❌ 不要插队
+ if isWaffoEnabled() { ... }
```

### 4.2 新功能必须用独立文件承载

WCheckout 这种规模的接入，**99% 的代码应该在新建文件里**。具体结构：

```
service/wcheckout.go                       新增：HTTP 客户端、签名、token 管理
controller/topup_wcheckout.go              新增：HTTP handler
setting/operation_setting/payment_wcheckout.go   新增：配置结构（如果上游没有合适的位置）
web/default/src/features/system-settings/payment/wcheckout-settings-card.tsx   新增
web/default/src/features/topup/components/wcheckout-button.tsx   新增
```

对既有文件的"插入式"改动仅限：

- `model/option.go`：追加 option key（末尾）
- `controller/topup.go::GetTopUpInfo`：追加 if 分支（末尾）
- `router/api-router.go`：追加路由行（路由组末尾）
- `web/default/src/features/system-settings/payment/section-registry.tsx`：注册新卡片
- `web/default/src/features/topup/`：注册新按钮
- i18n 文件：追加翻译 key

### 4.3 命名前缀隔离

- Go 标识符以 `WCheckout` 开头：`WCheckoutEnabled`、`RequestWCheckoutPay`、`WCheckoutWebhook`
- React 组件以 `WCheckout` 开头
- i18n key 用独立命名空间或前缀：`wcheckout.settings.title`
- option key 严格全大写驼峰 `WCheckout*`，跟上游 `Stripe*` / `Creem*` / `Waffo*` 并列

### 4.4 不重构上游既有代码

哪怕看到上游代码有以下情况都**忍住**：

- 重复代码（DRY 违反）
- 命名风格不一致（驼峰/下划线混用）
- 缺少错误处理
- 注释不全
- 文件超过 1000 行

**理由**：每一次重构都是一次未来的合并冲突。重构上游代码 = 把维护责任永久转移到自己头上。

如果某段上游代码确实有 bug，**优先给上游提 PR**；如果上游不接受，再考虑在 fork 里 patch。

### 4.5 上游 PR 优先

如果定制功能可能对上游也有价值（如 WCheckout 接入、bugfix），**先尝试给上游提 PR**。上游接受了，下次同步自动消化，零维护成本。

判断标准：

- ✅ 通用功能、bug 修复、文档改进 → 提上游 PR
- ❌ WSPN 品牌相关、内部部署配置、SaaS 客户专属逻辑 → 仅本 fork

---

## 5. 冲突热点与解决策略

按方案 C 的纪律，长期冲突点收敛到以下几个文件。每次同步如出现冲突，按下表处理：

| 文件 | 冲突原因 | 解决策略 |
|---|---|---|
| `model/option.go` | 上游也加了 option key，跟你的追加位置碰头 | 保留双方所有 key，本地的放最后 |
| `controller/topup.go::GetTopUpInfo` | 上游加了新支付方式 if 分支 | 保留双方的 if 分支，本地的放最后 |
| `router/api-router.go` | 上游加了新路由 | 双方路由都保留，本地的放路由组末尾 |
| `web/default/src/features/system-settings/payment/section-registry.tsx` | 上游加了新支付卡片 | 双方卡片都保留 |
| `web/default/src/features/topup/*.tsx` | 上游改了充值 UI | **优先采用上游版本**，重新打补丁，因为上游 UI 演进快 |
| `go.mod` / `go.sum` | 依赖版本冲突 | 接受上游版本，跑 `go mod tidy` |
| `package.json` / `bun.lock` | 前端依赖冲突 | 接受上游版本，跑 `bun install` |

**通用解决流程**：

```bash
# 冲突发生时
git status                       # 看哪些文件冲突
# 对每个冲突文件，手工编辑保留双方内容
git add <file>
git merge --continue

# 如果某个冲突过于复杂，先放弃合并回到分叉点重新评估
git merge --abort
```

---

## 6. 定制改动清单（保持更新）

下表记录所有当前在 `w` 分支上、相对 `upstream/main` 的定制改动。每次新增/移除定制功能时更新这张表。

| 类别 | 改动 | 关键文件 | 备注 |
|---|---|---|---|
| 部署 | GitHub Actions CICD 工作流 | `.github/workflows/deploy.yml` | ECR 推送 + ArgoCD 同步 |
| 部署 | 禁用上游所有 workflow 自动触发 | `.github/workflows/*.yml` | 改为 `workflow_dispatch` only |
| 部署 | Helm chart 配置 | （在 wspn-helm-deploy-eks-apps） | 外部仓库管理 |
| 定价同步 | BytePlus（AK/SK 签名）与阿里百炼海外版的渠道价格同步，生成计费表达式 | `controller/custom_pricing_sync*.go`；`controller/ratio_sync.go`（仅在请求前插入 9 行钩子，另在结果组装处加 1 个 `expr_errors` 字段 + 1 行调用 `custom_pricing_sync_validate.go`：上游表达式在本站存不下来时（如用量表达式而本地没有任务插件提供该模型）预览里标记并跳过，而不是整批保存失败；只用 `u("characters")` 的线性按字符任务表达式（TTS）自动换算成本站语音转发的普通表达式 `tier("base", p * <每百万字符美元>)`，预览里注明来源表达式）；`aurora/.../models/custom-byteplus-pricing-card.tsx`，由计费设置页的「上游价格配置」页签（`custom-upstream-pricing-config.tsx`，在 `ratio-settings-card.tsx` 与 `billing/section-registry.tsx` 注册）承载，新增上游凭证在该文件加卡片；i18n 三个 locale 顶部 fork 区追加 7 个 key | 选项 `BytePlusPricingAccessKeyID` / `BytePlusPricingSecretKey`（未改 `model/option.go`） |
| 价格同步表格 | 当前价格列的「Includes request rules」长表达式不再把表格撑宽（表格单元格默认 nowrap 压过了 break-all） | `aurora/.../models/upstream-price-cells.tsx` 仅为该元素 class 追加 `whitespace-normal`；`web/` 未改 | 从上游移植该文件时若整份采用上游版本，需重新加上这一处 |
| 价格同步亏本提示 | 同步表格里每个上游价格标注渠道名；上游成本高于当前售价标「亏本风险」，同模型多上游中最贵的标「来源中最高」；页面顶部汇总亏本风险清单 | `aurora/.../models/custom-price-risk.tsx`（新文件）；`upstream-price-cells.tsx` 加 1 行 import + 1 行组件；`upstream-ratio-sync.tsx` 加 1 行 import + 1 行组件；三个 locale 顶部 fork 区追加 4 个 key | 仅比较输入/输出单价（美元/百万 token，未计分组倍率）；阶梯数不同时只比最贵档 |
| 定价预览页签 | 计费设置页新增「定价预览」页签：列出已启用渠道里无价格的模型；点「检查上游价格」后补充价格差异与亏本风险，可按问题类型筛选，并显示厂商定价（优先读 z.ai/DeepSeek(峰时价)/Kimi/Anthropic/xAI 官方价格页，阿里自家 qwen 模型读百炼国际站完整分档价（需启用的国际站阿里渠道，`controller/custom_vendor_alibaba.go`），不再使用 models.dev（OpenAI、Google 的来源见下方「定价以厂商为准」一行）；官网页面改版时需修 `controller/custom_vendor_pages.go`），亏本风险可多选并一键从高价渠道移除模型（需确认）；多档计费按输入长度拆分后逐段对比（`custom-price-risk.tsx` 的 `alignSegments`） | `aurora/.../models/custom-pricing-preview.tsx`（新文件）；`ratio-settings-card.tsx` 加页签类型/标签/渲染共 4 行；`billing/section-registry.tsx` 的 `visibleTabs` 追加 `pricing-preview`；`controller/custom_channel_model_remove.go`（新）+ `router/channel-router.go` 路由表加 1 行 `/remove_models`；`controller/custom_vendor_prices.go` + `custom_vendor_pages.go`（新，夹具在 `controller/testdata/vendor_pages/`）+ `router/api-router.go` 的 ratio_sync 组加 1 行 `/vendor_prices`；`upstream-ratio-sync.tsx` 仅给 `getDefaultEndpointForChannel` 加 `export`；三个 locale 顶部 fork 区追加 10 个 key | 无价格判定：有效配置里没有 ModelPrice、ModelRatio 或有效计费表达式 |
| 厂商价格目录 | 厂商参考标价入库：每天抓取（官方价格页、阿里百炼）并保留变更历史；单次变动超过 3 倍或来源条目锐减时不覆盖旧数据，转待审核；变更发飞书告警；管理员可手填价格（优先级最高）。入口：计费设置「上游价格配置」页签 | `model/custom_vendor_price.go`、`controller/custom_vendor_catalog.go`（新）；`model/main.go` 的 AutoMigrate 列表加 3 个模型；`main.go` 加 1 行 `go controller.StartCustomVendorPriceRefresh()`；`router/api-router.go` 加 1 行 `RegisterCustomVendorPriceRoutes`；`aurora/.../models/custom-vendor-price-catalog.tsx`（新） | 新表 `custom_vendor_prices`、`custom_vendor_price_changes`、`custom_vendor_price_sources`；告警走现有 Lark 告警 webhook |
| 支付 | WCheckout 稳定币支付集成 | 见第 4.2 节文件列表 | _待集成_ |
| 定价以厂商为准 | 厂商价格目录作为价格同步的一个来源「厂商标价」（预设 ID -102）：手填价优先，其次厂商自己的来源；分档变成 `len <= N ? …` 分支，名字含 claude 的模型带 Anthropic 的缓存写入倍数（cc 1.25x、cc1h 2x）；没有输出价的不提供。来源（2026-11-10 起）：z.ai / Kimi / Anthropic / xAI / DeepSeek / Google 的官方价格页，阿里百炼接口，OpenAI 取自 OpenRouter（OpenAI 官方价格页拒绝程序访问）：先读公开模型列表里的 `openai/*`，再逐个读该模型的 endpoints，取 OpenAI 自己、不带 service tier 的那个端点的价（模型列表每个模型只给一个价，可能是别家区域端点、贵 10% 的价，2026-11-12 的 `gpt-5.6-sol` 即如此；flex / priority 不取；OpenAI 自己不提供的模型保留列表价；endpoints 读不到的模型本次不更新）。字节两个来源（`controller/custom_vendor_bytedance.go`，夹具 `byteplus.md`、`volcengine.md`）：`byteplus` 读 BytePlus ModelArk 价格页的 Standard 表（美元、带日期的模型 ID，同时登记去掉日期的名字）和旁边的音频输入表；`volcengine` 读火山方舟价格页的第一张表「在线推理（常规）」（人民币，按单独的设置项 `VendorPriceCNYPerUSD` 换算，在「上游价格配置」的 `custom-vendor-currency-card.tsx` 里填写，汇率写在来源名里；未填写时该来源报错、不读取，不使用全局的 `USDExchangeRate`，因为收款货币是美元时它是 1；只收 doubao 模型；版本号的点和横线两种写法都登记）。两页还读视频（seedance，按「分辨率 × 是否含输入视频」的每百万 token 价）、图片（seedream，按张，1.5K 上下两档、图层拆分、输入图）和向量模型（文本/图片输入价，表达式里用 `img`）。任务类模型的价格以「用量项单价 + 条件」存在 `tiers` JSON 的 `usage`/`when` 里（没有新增数据库列），同步时 `customVendorUsageExpr` 按该模型任务插件声明的维度生成规范表达式（如 `u("resolution") == "480p" && u("video_input") == "none" ? tier(…) : …`），插件没声明的模型名不提供；定价预览里这类模型的厂商价显示为「每张」或「每百万 token」，是否与厂商一致按表达式文本比较。volcengine 只收字节自家 doubao 模型；byteplus 同时收录页面上的其他厂商模型（如 `deepseek-*`、`glm-*`）及 DeepSeek 峰谷时段行（校验页面 `(UTC+8) Monday to Friday, 09:00-12:00 and 14:00-18:00` 窗口说明，变更时回退为仅保留峰时价），离线推理与 3D 模型仍不收；本站在售的带日期快照名（如 `doubao-seed-2-1-pro-260715`）在 `resolveCustomVendorPrices` 里取其系列价。DeepSeek 存峰/谷两档（tier 的 `band`），生成与内置表达式相同的峰谷表达式，页面上的峰时窗口说明变了就只存峰时价且不提供；Google 读标准档的文本输入/输出/缓存、≤200k 分档、音频输入价（`ai`）、按日期生效的价格，按分钟/按张/按输出模态计价的模型不收；OpenAI 的长提示 override 变分档，缓存写入价为 `cc`。额外维度（`cache_write`、`audio_input`、`band`）只存在 `tiers` JSON 里，没有新增数据库列。在「上游价格同步」选该来源、勾选整列、预览确认后保存。定价预览页签新增问题类型「与厂商标价不一致」（比较输入/输出单价，按输入长度分段对齐；峰谷计价的比较峰、谷两档），峰谷表达式的当前价显示峰时价并标「峰时」；「无价格」的模型可选一个上游或「厂商标价」（排第一）、勾选后直接取价保存（`custom-unpriced-fill.tsx`，复用同步页的预览确认与保存，不会动已有价格的模型）；任意行点渠道名可标记把该模型从该渠道移除（复用 `/api/channel/remove_models`）；「上游成本」列对非亏本行显示服务该模型的各渠道的上游价（选了取价来源则显示该来源），取不到价时显示「—」并在悬停提示里给出原因（表达式存不了、上游价目读不懂、该渠道取价失败、来源没列这个模型）；勾选亏本风险后可点「改用该渠道的价格」把售价改成该渠道的上游价（`custom-unpriced-fill.tsx` 的 `CustomSavePricesButton`，与无价格取价共用预览确认和保存；同一模型勾了多个渠道取最贵的）。从渠道移除模型的同时把它们写进该渠道的上游模型忽略列表（`settings.upstream_model_update_ignored_models`，`custom_channel_model_remove.go`），否则上游模型同步会再加回来。可视化编辑器读不了的表达式（多档同名、条件多套括号、项的顺序不同、只有输入价）由 `custom-price-risk.tsx` 的 `readLooseTiers` 读出单价，用于显示和亏本比较。「价格差异」来自后端对整条表达式的文本比较；`comparePriceParts` 逐项（输入、输出、缓存读写、图片、音频、分档界限、请求规则）比较，只是写法不同的不再算差异，输入输出相同但其他项不同的在上游成本下方列出具体项。`comparePriceParts` 对没单独定价的项按计费引擎的回退价比较（缓存和媒体输入按输入价，媒体输出按输出价，`cc1h`/`cc12h` 按短写入价的 1.6/2 倍），多档时标出档位。任务类表达式用前端的表达式求值器处理：`getUsagePriceRange` 给出每单位（每百万 token/每秒/每张）的价格区间用于显示，`chargesSameUsage` 按厂商各档的用量逐一试算来判断是否与厂商价一致（不看写法）。阿里厂商价（`custom_vendor_alibaba.go`）带上显式缓存创建价 `input_token_cache_creation_5m` 作为 `cc`。「无价格」徽标悬停显示原因。「无价格」还包括：表达式或旧价格收费为 0 的（`chargesNothing`），以及 `/api/option/model_pricing/issues` 报告插件无法计费的任务模型（未配置、用量键不兼容）。阿里百炼国际站渠道的取价（`custom_pricing_sync_alibaba.go`）：按张计价且由任务插件服务的模型生成 `tier("image", u("image_count") * 单价)`；DeepSeek 的忙/闲时两档价生成峰谷表达式（峰时固定为北京时间每天 08:00-22:00，接口只给档名不给时段，时段取自百炼的 DeepSeek 模型文档，其他厂商的分时价不转换）；每日刷新后的亏本检查（`controller/custom_vendor_underpriced.go`）：把在售模型的现价（倍率价先转成表达式）与厂商标价表达式逐项求值比较——token 模型比输入/输出/缓存读写/音频/图片在每个输入长度分档两侧的单价，任务模型比插件声明的每个条件组合下每个用量项的单价——低于标价 0.1% 以上的列进 Lark 卡片「售价低于厂商标价」，名单不变不重复发（进程内记忆，重启后会再发一次）；同时读一次市场汇率（Frankfurter 的欧洲央行参考价），市场汇率比 `VendorPriceCNYPerUSD` 低 1% 以上时在卡片里提示，并把市场汇率写进 volcengine 来源的状态说明；汇率改动导致的价格变化（来源名里的汇率变了）不再被 3 倍跳变保护拦成待审核；按秒计价的视频（`video_ratio` 一口价，或 `video_ratio_480p/720p/1080p` 按分辨率）生成 `u("resolution") == "480P" ? tier("480P", u("seconds") * 单价) : …`，分辨率取该模型任务插件声明的那几档，哪一档百炼没给价、插件还按别的维度（如 `audio`）计价、或本网关没有插件计量该模型的秒数，就不转换并给出原因；读不懂的模型连同原因放在同步结果的 `custom_skipped`，由 `ratio_sync.go` 以 `skipped` 返回（3 处 `// Fork`） | `controller/custom_vendor_sync.go`、`controller/custom_vendor_sources.go`（新，Google 与 OpenAI 解析，夹具 `testdata/vendor_pages/google.md`、`openrouter.json`）；`custom_pricing_sync.go` 的 `fetchCustomPricingSync` 加 1 个分支；`ratio_sync.go` 的 `GetSyncableChannels` 追加 1 个预设；`custom_vendor_catalog.go` 的 `/vendor_prices` 返回加 `syncable`；aurora：`models/constants.ts`、`upstream-ratio-sync-helpers.ts`（显示名）、`channel-selector-dialog.tsx`（预设判断加 1 个 ID）、`custom-price-risk.tsx` 的 `matchesVendorPrice`、`custom-pricing-preview.tsx` | 不自动改价：厂商价变动只进目录并发飞书卡片（`pkg/larknotify/vendorprice.go` 的 `VendorPriceCard`，文案在 `i18n/locales/*.yaml` 的 `lark.vendor_price_*`，发到告警机器人）：价格变动、超 3 倍待审核、新上架模型、来源从可读变为不可读（只报一次）；本站在售的模型带标记。改价要人工在同步页确认 |
| 厂商标价：腾讯 | 厂商价格目录的来源 `tencent`：读腾讯云国内站 TokenHub「模型价格」页（`cloud.tencent.com/document/product/1823/130055`，服务端渲染的 HTML 表格；国际站价格页对程序访问返回人机验证，不读）。只收腾讯自家的语言模型（`model` 以 `hy` / `hunyuan` 开头），其他厂商托管在 TokenHub 的模型由各自厂商的来源定价；页面按地域各有一张表，取先出现的那张（广州）；带输入长度条件或峰谷计费的行不收；页面「注意」里写明的限时折扣（「至 … （北京时间），X 模型调用费用按目录价格的 N% 结算」）在截止时间前按折后价入库，来源名里注明折扣和截止时间，到期后自动回到目录价。人民币按 `VendorPriceCNYPerUSD` 换算（与火山方舟共用，未填写时该来源报错）。图片 / 视频 / 语音等按 token 用量或按秒计价的模型不收 | `controller/custom_vendor_tencent.go`（新）、夹具 `controller/testdata/vendor_pages/tencent.html`；`custom_vendor_pages.go` 的来源列表加 1 项、`custom_vendor_catalog.go` 的优先级列表加 1 项并让汇率提示也写到该来源；`custom_vendor_bytedance.go` 抽出 `customVendorCNYPerUSD`；前端 `custom-vendor-currency-card.tsx` 的说明文字（7 个语言文件同一个键） | 页面改版读不到时该来源报错并保留旧数据；折扣说明的句式变了则按目录价入库（偏高，不会少收） |
| 首页 | 「支援你常用的 Agent 工具」加 WorkBuddy、Coze；宽屏 5 列 | `aurora/src/features/home/components/sections/agent-tools.tsx`；WorkBuddy 图标在 @lobehub/icons 6.x 才有，本仓库锁 5.x，故取其彩色图标存为 `aurora/src/assets/brand-icons/workbuddy.svg` 并在 `lib/lobe-icon.tsx` 的 `CUSTOM_ICONS` 注册；Coze 用 coze.cn 当前品牌标（`brand-icons/coze.png`，键名 `CozeMark`，库里的旧 `Coze` 图标仍用于渠道类型） | 图标库升到 6.x 后可删 WorkBuddy 的本地 SVG |
| 任务插件 | Kling 插件增加 `kling-video-v3` / `kling-video-v4` 两个按秒计费名：上游发送官方的 `kling-v3` / `kling-4.0`，用量事实为 seconds + resolution + audio（v3，按 mode std→720p / pro→1080p / 4k，sound 开关）或 seconds + resolution + reference（v4，任何图片/视频/元素输入即 reference；未给时长先按 30 秒预扣、按输出时长结算），与上游网关 aigc 的按秒表达式一致；官方名仍按 units 计费 | `plugins/tasks/kling/plugin.js`（meta 前常量块 + usageProfiles + `perSecondUsage`/`outputSeconds`，extractUsage / parseSubmitResponse / extractUsageOnComplete 各加几行）；测试 `plugins/kling_responses_test.go` 的 `TestKlingPerSecondAliases` | 上游每次改 Kling 插件都要重新合这几处；豆包插件同类改法见 OVERSEAS_MODELS |
| 任务插件 | 豆包插件增加语音合成模型 `seed-tts-2.0`（仅 New API 上游）：原生路由 `POST /api/v3/tts/unidirectional`（本站同时以 `/doubao/api/v3/tts/unidirectional` 提供），请求体原样发往上游网关的 `/doubao/api/v3/tts/unidirectional`（渠道密钥作 `Authorization: Bearer`），同步返回上游的 JSON（`audio_base64` 等），结果不落库（`retainResult: false`）。用量事实 `characters`（单位 token，即按每百万字符显示单价）：提交时按 `req_params.text` 的字符数（Unicode 码点）预扣，按响应的 `usage.text_words` 结算（须为 1–3000 的整数，否则保留预扣）；上游非 2xx 或响应里没有音频则提交失败、不计费；`text` 为空、缺 `speaker` 或超过 3000 字符在解码时直接 400，不预扣也不发上游。火山引擎直连（vendor）不支持（火山的同名接口在另一域名、鉴权头不同），构建请求时报错。`/v1/responses` 上对该模型直接报错，未做 OpenAI `/v1/audio/speech` 转换。因为本站插件现在能计量 `characters`，价格同步对该模型不再把上游的 `u("characters")` 表达式换算成语音转发的普通表达式，而是原样保留 | `plugins/tasks/doubao/plugin.js`（meta 前 `SPEECH_*` 常量块 + `speechTask`/`speechCharacters`，models / usageProfiles / routes 各加一项，`native.createSpeech`，buildSubmitRequest / parseSubmitResponse / extractUsage / extractUsageOnComplete / Responses 解码各加一个 `// Fork:` 分支）；测试 `controller/plugin_native_e2e_test.go` 的 `TestDoubaoSpeechOnNewAPIUpstream`，`controller/custom_pricing_sync_test.go` 的 `TestCustomCharacterExpressionConversion` 改用无插件的模型名 | 上游每次改豆包插件都要重新合这几处；插件版本号未改；旧式按次价格（ModelPrice）下每次请求按一次计费，不随字符数变化 |
| 流式用量 | Claude 格式（`/v1/messages`）的流式请求转成 chat completions 发给上游时的用量：火山方舟 / BytePlus 渠道保留 `stream_options.include_usage`（OpenAI 适配器对非 OpenAI/Azure 渠道类型会删掉它，方舟不带这个参数就不返回流式用量）；上游不返回用量时的本地估算也统计 Claude / Gemini 格式请求的输出（原来只按 chat relay mode 统计，这两种格式的输出被记成 0，输出不计费） | `relay/channel/volcengine/adaptor.go` 的 `ConvertClaudeRequest`、`relay/channel/openai/helper.go` 的 `processTokenData`（各 1 处 `// Fork`）；测试 `relay/channel/volcengine/adaptor_test.go`（新）、`relay/channel/openai/stream_tool_billing_test.go` | 同步上游时若上游已修复这两处，删除 fork 改动 |
| 渠道进价记录 | 每天随厂商标价刷新，按价格同步的方式读一遍每个启用渠道的价目表，只记该渠道在售模型（按上游的模型名）的价格，价格变了才新增一行，价目表里消失的模型记一行空价（表 `custom_channel_prices`：渠道、上游模型名、生效时间、价格 JSON；已在 PostgreSQL 16.15、MySQL 8.0.46、SQLite 上实测建表与读写）。指向字节官方接口的渠道（`*.bytepluses.com` / `*.volces.com`）价目表里没有的模型取价格目录里对应来源的标价。上游账单对账用这份记录给我方每小时的用量定价，得出「应付成本」：按当时生效的价格，早于首次记录的用量按首次记录的价格并标注；价格取决于小时汇总里没有的信息（每次请求的输入长度、视频分辨率）时给出最低到最高的区间。价格同步读取上游 `/api/pricing` 时，若该模型的任务插件有自己的价格（`billing_plugin_variants`）且各插件一致，以插件价为准（原来只读模型级价格，会取到上游没在用的价，例如 0） | `model/custom_channel_price.go`（新）、`controller/custom_channel_prices.go`（新）、`model/reconciliation_bill.go`（`UpstreamBillExpected`）、`model/main.go`（AutoMigrate 加 1 行）、`controller/ratio_sync.go`（2 处 `// Fork`：读 `billing_plugin_variants`；把各上游价目表交给记录器）、`controller/custom_vendor_catalog.go`（每日循环里调用）；前端 `aurora/src/features/reconciliation/upstream-bill-dialog.tsx`、`api.ts`；测试 `controller/custom_channel_prices_test.go`（新）。进价历史查看：`GET /api/ratio_sync/channel_prices`（可按 `channel_id` 过滤，最新在前，最多 2000 条；`middleware/access_token_routes.go` 加 1 条 `option:read` 规则），「上游价格配置」页签底部的「渠道进价历史」（`aurora/src/features/system-settings/models/custom-channel-price-history.tsx`，新；按渠道筛选、按模型名搜索，每行显示生效时间、价格和变动前价格） | 折扣系数未做：转售渠道按其报价计，线下折扣不体现 |
| 分销商呼叫记录与稽核 | 组织钱包计费的消费日志记下计费当时的比例：客户/自用的折扣在 `other.org_discount_ratio`（任务日志即使为 1 也记，用来和此前没记的旧任务行区分），分销商为客户调用付的批发折在 `other.admin_info.org_wholesale_ratio`（客户拿不到 admin_info）；呼叫记录按日志里记的比例显示实付，不再按当前配置现算（旧任务行和没记批发折的旧行才回退到当前配置），分销商和平台管理员的视图多一行批发成本（`cost_quota` / `cost_ratio`，CSV 多两列），客户自己的视图和导出不带。稽核：`org.update` 只记实际改动的设置（JSON，模型按新增/移除），稽核列表给 `org:` / `user:` / `workspace:` 目标补名称（`target_name`），前端把各动作的详情转成一句话（旧行的 Go map 格式也能读）。钱包页充值金额带 `$`。已在 PostgreSQL 16.15、MySQL 8.0.46、SQLite 3.50.4 上实测稽核名称查询与呼叫记录读取，无表结构变更 | `service/log_info_generate.go`（`attachOrgCharge`）；`service/task_billing.go`（3 处 `// Fork` 调用 + `attachTaskOrgCharge`）；`model/org_usage.go`、`model/org_audit.go`、`model/log.go`（两个计算字段）；`controller/organization_admin.go`（`orgUpdateAuditDetail`）、`controller/organization_sso_usage.go`；`aurora/.../organization-console/audit-detail.ts`（新）、`audit-panel.tsx`、`call-records.tsx`；`aurora/.../wallet/components/recharge-form-card.tsx` | `ListOrgLogs` 多一个 `resellerView` 参数：只有分销商和平台管理员的入口传 true；同步上游 `task_billing.go` 时保留三处 `attachOrgCharge` / `attachTaskOrgCharge` 调用，否则新的任务行又会回退到当前配置 |
| 安全加固（2026-11-13 审查） | fork 自有代码的一批修复。**组织密钥**：只有密钥主人能把个人密钥绑进组织；成员被移除/退出/停用、工作区删除、分销商管理员被停用或撤销时，其组织密钥一并停用，主人在身份失效期间不能重新启用。**邀请**：开户邀请的激活码只在邮件发不出去时才返回给邀请人，列表不再带激活码；邀请管理员需 owner。**BYOK**：私有分组只给主人自己的渠道计价（后续任务沿用平台渠道、分销商路由时按用户自己的分组计费）；BYOK 地址保存时和每次请求前都校验内网；巡检、身份探测、上游监控、阿里厂商价来源、每日渠道进价记录、账单对账一律只处理平台渠道。**支付**：WonderGate 入账改用真正的行锁并只从 pending 入账一次，金额走统一上限校验，token 模式不足 1 美元的金额拒绝；验签失败不再把期望签名写进日志；订阅的第三方支付要求二次验证。**其他**：客户自己的用量报表不带分销商成本；分销商聚合呼叫记录不带客户终端 IP；客户划拨有钱包上限；飞书密钥不返回给访问令牌；飞书卡片的值不能 @所有人 或伪装链接；MCP `get-generation` 按用户可见范围裁剪；CloudFront 来访地址只在直连对端是受信代理时采用；厂商价格跳变保护覆盖各档各项价格并拒绝 NaN；后台任务协程带 recover；内存版每日 token 计数饱和不回绕 | `model/organization.go`（`disableOrgTokens`、`HasActiveOrgTie`、`GetTokenOrgId`）、`model/reseller_admin.go`、`model/channel.go`（`GetPlatformChannels`）、`model/topup.go`（`RechargeWonderGate`）、`service/byok.go`（`ValidateByokBaseURL`）、`controller/organization_*.go`、`controller/reseller.go`、`controller/topup_wondergate.go`、`controller/upstream_*.go`、`controller/reconciliation_*.go`、`controller/custom_vendor_*.go`、`middleware/real_client_ip.go`、`pkg/larknotify/card.go`、`mcpserver/account_tools.go`、`common/limiter/token_window.go`；上游文件里只动 fork 自己的块：`relay/helper/price.go`（`HandleGroupRatio` 的 `// Fork` 段）、`middleware/distributor.go`（`SetupContextForSelectedChannel` 开头的 `// Fork` 段）、`controller/token.go`、`controller/option.go`、`router/api-router.go`（订阅路由加 `Require2FAEnabled`） | 同步上游时保留上述 `// Fork` 段。**未修、属上游代码**：`/api/pricing` 的 `enable_groups` 会带出 `user-<id>` / `reseller-<id>` 私有分组名（`model/pricing.go`）；转发用的 HTTP 客户端不做连接时内网校验（`service/http_client.go` 及各渠道适配器），所以 BYOK 地址仍有极窄的 DNS 重绑定窗口；Midjourney / remix / 任务插件的后续请求按原任务渠道走而不看分组（`relay/mjproxy_handler.go`、`relay/relay_task.go`），其计费漏洞已在 fork 的计价段堵住 |
| 安全加固补充（2026-11-13） | 上游监控与探测路由（`/api/admin/upstream/*`）在 `AdminAuth` 之外按渠道权限放行：查看要 `channel.read`，探测与改探测配置要 `channel.operate`，设置/测试价格地址要 `channel.sensitive_write`；BytePlus / 阿里账单拉取的访问令牌权限改为 `billing:write`；`bd:write` 令牌不再继承主人的 `bd.manage`；MCP 排行榜跟随 rankings 模块开关并排除 BYOK 流量；BYOK 渠道的故障不再发飞书告警；创建邀请加限流；计费路径上查分销商归属出错时拒绝请求而不是当作非客户；WonderGate 被拒付的订单保持 pending（只有订单关闭才标失败），重试成功仍能入账；有进行中的退款申请时不能把个人余额转成分销商额度；退款模块（当前无路由）的状态流转改为带条件更新并校验影响行数；稽核详情按字符边界截断 | `router/api-router.go`、`middleware/access_token_routes.go`、`middleware/header_nav_enabled.go`（新）、`controller/bd.go`、`controller/reseller.go`、`controller/topup_wondergate.go`、`mcpserver/account_tools.go`、`service/lark_notify.go`、`service/refund.go`、`model/refund_request.go`、`model/reseller.go`（`resellerOrgIdOfCustomer`）、`model/organization.go`、`model/org_audit.go` | 管理员默认没有 `channel.sensitive_write`，需要设置上游价格地址的管理员要单独授权 |
| 分销商客户直接充值 | 平台对分销商开通资格（`organizations.direct_pay_enabled`）后，分销商建客户时可选「客户直接充值」（`organizations.funding_mode = direct`，建档后不可改，解绑后保留）。这类客户的所有者/管理员在钱包页在线付款，钱进客户组织的钱包；每次调用只扣客户钱包（刊例价 × 客户折扣；带折扣的请求按整笔累计刊例金额取整一次，钱包实扣与用量汇总记的实付一致，见 `OrgWalletFunding.stdConsumed` / `TaskOrgFunding.StdConsumed`，划拨客户同样适用），不扣分销商钱包，批发价照常记入用量汇总，并多记一列分润 `org_usage_daily.commission_quota`（客户价 − 批发价，可为负）。分销商不能向这类客户划拨或回收；分销商被暂停时这类客户继续可用；解绑时客户转为平台直客（余额和密钥保留，折扣和模型限制清空）。组织钱包只收在线付款：兑换码和订阅对其成员关闭。入账流水类型 `topup`（带订单号）；WonderGate 冲正从组织钱包扣回（不扣到负数，流水类型 `chargeback`）。新表 `org_top_ups`（订单号 → 组织）。已在 SQLite 3.50.4、MySQL 8.0.46、PostgreSQL 16.15 上实测：从发布版表结构升级并重复迁移两次、旧行读写、建客户、入账、冲正、解绑 | **上游函数里只有两处 `// Fork` 段**：`model/topup.go::creditTopUpQuota` 开头（自费组织成员的付款转入组织钱包）、`model/user_cache.go::syncCreditUserQuotaCache`（这种付款不加个人余额缓存）。其余在 fork 文件：`model/org_topup.go`（新）、`controller/organization_topup.go`（新）、`middleware/block-reseller-customer.go`（`OrgTopUpGate`）、`model/organization.go`、`model/reseller.go`、`model/org_usage_daily.go`、`model/task.go`（`TaskOrgFunding.DirectPay`）、`service/org_funding.go`、`service/quota.go`、`service/task_billing.go`、`relay/common/relay_info.go`（fork 字段块加 `OrgDirectPay`）、`router/api-router.go`（6 条付款路由的 `BlockResellerCustomer` 换成 `OrgTopUpGate`；加 2 条查询路由）、`model/main.go`（AutoMigrate 加 1 行）；前端 `aurora/.../wallet/index.tsx`（少量条件）、`wallet/components/recharge-form-card.tsx`（`hideRedemption`：组织钱包不显示兑换码区和它的停用提示）、`wallet/components/org-wallet-notice.tsx`（新）、`organization-console/customers-tab.tsx`、`customer-topups.tsx`（新）、`organizations-admin/index.tsx` | 同步上游时保留那两处 `// Fork` 段：上游新增的支付方式只要仍经 `creditTopUpQuota` 入账、并在入账前把订单标为成功，就自动适用，不需要逐个支付方式改。付款路由必须挂 `OrgTopUpGate`（它在请求结束后把新订单记到组织名下）。客户所有者可自行脱离分销商（`POST /api/organization/reseller/leave`，仅自行充值的客户）；其他支付渠道的拒付由管理员在对账页财务页签按订单号登记（`POST /api/admin/topup-orders/chargeback`，订单标为失败、从组织钱包扣回、已消耗部分冲减分销商分润；WonderGate 订单仍走网关对账）。未做：组织钱包的在线退款申请（退款模块当前没有路由；线下退款后由管理员在组织的「调整余额」里扣减） |
| 分润结算与财务数据 | **结算**：每月 3 日起（UTC+8 月界）由后台任务关上月的账，把直充客户的分润按「分销商 × 客户 × 月」写成结算明细（`reseller_settlement_items`，写入后不改）；关账后用量再变动（任务晚结算/退款）记一条 `late_usage` 调整。客户在账期结束前 120 天内用可拒付的支付方式付过款，其当期分润冻结 120 天（环境变量 `RESELLER_COMMISSION_HOLD_DAYS`、`RESELLER_COMMISSION_HOLD_PROVIDERS`，默认 Stripe/Creem/Waffo/Waffo Pancake）。调整表 `reseller_settlement_adjustments`（拒付、关账后修正、人工；`type+ref` 唯一）。打款登记 `reseller_payouts`：一次结清该分销商全部可结算明细和未抵扣调整，金额由服务端计算；净额为负时可从分销商钱包整笔扣回（流水类型 `clawback`）。拒付或冲正时已消耗的部分按该客户累计分润率（累计分润 ÷ 累计实付，脱离后的消耗也计入分母）冲减分销商分润；分销商取自用量记录而不是当前绑定关系，客户脱离或被解绑之后发生的拒付仍会冲减。同一客户多笔拒付合计冲减不超过它带来的分润。分销商控制台多「收益」页签（仅开通直充的分销商可见）。**财务**：对账页多「财务」页签（`GET /api/admin/reconciliation/finance`）：收款（按来源与支付方式）、非现金入账、按客户类型的收入与应付分润、各分销商应付分润的期初/计提/调整/已付/期末、各类余额的期初/期末（取自每日快照表 `finance_balance_snapshots`，上线当天起才有）。已在 SQLite 3.50.4、MySQL 8.0.46、PostgreSQL 16.15 上实测建表（重复迁移两次）与关账、调整、打款、扣回、报表查询 | 全部在 fork 文件：`model/reseller_settlement.go`（新）、`model/finance_report.go`（新）、`controller/reseller_settlement.go`（新）、`model/org_topup.go`、`model/topup.go::ReverseWonderGateTopUp`（fork 函数）；`router/api-router.go`（对账组加 1 条、新增结算路由组、分销商组加 4 条）、`middleware/access_token_routes.go`、`model/main.go`（AutoMigrate 加 4 行）、`main.go`（加 1 行 `go controller.StartFinanceDailyJobs()`）；前端 `aurora/src/features/reconciliation/finance-tab.tsx`、`finance-settlement.tsx`、`finance-api.ts`（新）、`reseller-console/earnings-tab.tsx`（新） | 支付手续费系统不记录，财务从各支付渠道账单取；历史月份的期初/期末余额无法补出；个人余额的 WonderGate 冲正没有独立时间记录，不在财务页签体现。后台任务每小时跑一次（快照每天只写一次，关账可重复执行），只在主节点 |
| 客户界面标明所属分销商 | 分销商客户的相关界面写明它是哪家分销商的客户（顶栏不显示：2026-11-18 起去掉了「由 X 提供服务」，`system-brand.tsx` 恢复为只做白标品牌替换）：「我的组织」页头徽标与说明、钱包页、退出分销商与退出组织弹窗、成员加入页、激活页、邀请邮件。展示名取分销商品牌名，未设品牌用分销商组织名（`model.ResellerLabelOfCustomer`）。**首位负责人为 owner**：分销商邀请来的第一位负责人在接受邀请或设置密码时成为该客户组织的 owner（`model.claimCustomerOrgOwnership`），之后的负责人仍是 admin；启动时 `backfillCustomerOrgOwners` 给存量的无主客户组织补上（跳过尚未激活的账号，幂等）。 | 全部在 fork 文件：`model/reseller.go`、`model/org_onboarding.go`（接受邀请、激活两处各调用一次）、`model/main.go`（启动回填）、`controller/reseller.go`（`/api/organization/context` 增加 `reseller_name`）、`controller/organization_onboarding.go`（两个预览接口增加 `reseller_name`、邮件里的组织名带上分销商）；前端 `aurora/src/features/organization-console/`、`wallet/`、`auth/activate/`、`components/layout/components/system-brand.tsx` | 不涉及上游文件。owner 才能任命其他管理员、才能让直充客户自己退出分销商，所以回填不能省 |
| 已有组织/个人绑定分销商 | 已在平台上的组织（由 owner）或没有组织的个人成为某分销商的客户，两个方向共用一张请求单 `reseller_bind_requests`：**分销商邀请**（按邮箱，附折扣报价，不查询也不透露该邮箱是否注册）或**客户申请**（凭分销商的加入码 `reseller_join_codes`，分销商回复报价）；双方都确认才生效，客户向平台付过费的（组织钱包有过入账或余额、个人有过付费充值或带余额转入）还要平台审批。状态：`pending_reseller` → `pending_customer` → `pending_platform` → `completed`，另有 `rejected` / `revoked`，等待分销商或客户的环节 7 天未答复按过期处理。**只以直充方式绑定**（生效时 `funding_mode` 置 `direct`），所以只有开通了直充资格的分销商能用；不可绑定：非 owner、非正常企业组织、非默认价格分组、已有分销商、有 BYOK 渠道、任何分销商的管理员（本家或别家）；个人另需在默认用户分组、没有仍在有效期内的订阅、余额不为负。申请、确认报价、生效三处各校验一次。个人生效时自动开一个单人组织（本人为 owner），可选把个人余额整笔转入组织钱包（流水类型 `transfer`）。生效后成员的个人密钥停用（沿用分销商体系规则）。**拒付冲减改为按分销商分摊**：一个客户先后给多家分销商带来过佣金时，各家按自己的佣金比例冲减，单号第二家起加后缀 `#r<分销商id>`，同一订单只算一次。 | 全部在 fork 文件：`model/reseller_binding.go`（新）、`controller/reseller_binding.go`（新）、`model/reseller_settlement.go`（`RecordChargebackAdjustment`）、`model/main.go`（两张新表）、`router/api-router.go`（`/api/reseller/join-code`、`/api/reseller/bind-requests*`、`/api/organization/reseller-binding*`、`/api/admin/organizations/bind-requests*`）、`middleware/access_token_routes.go`；前端 `aurora/src/features/reseller-binding/`（新）、路由 `/organization/bind`，入口在分销商控制台「客户」页签（顶部「邀请已有账号」按钮，客户列表下方的加入链接与邀请/申请列表；原「已有客户」页签已并入）、后台组织页「分销商绑定」页签、「我的组织」顶部横幅 | 不涉及上游文件。财务页未新增行：个人余额转入组织钱包是两个余额之间的划转，与分销商用个人余额买钱包额度（`rspur-`）同样不计入非现金变动。报价目前只含折扣，可用模型在绑定后由分销商用原有的「模型与定价」收窄 |
| 直充客户的收单手续费 | 直充客户每笔在线充值完成入账时，在同一事务里按支付通道的费率（付款金额的比例 + 每笔固定金额，默认 4%）算出收单手续费，记一条 `acquiring_fee` 调整（`reseller_settlement_adjustments`，`ref` 为订单号，一单只记一次，金额为负，不超过该笔充值），从该客户所属分销商的应结金额里扣；客户钱包仍按充值全额入账。充值被冲正或登记拒付时退回这笔费用（`ref` 加 `#back`）。费率存在选项 `ResellerAcquiringFees`（JSON：`default` 与按通道的 `providers`），在对账页「财务」页签的「收单手续费」里改，只对之后完成的付款生效；分销商在「收益」页签看到当前费率和每笔扣费。财务页签新增调整项列表；登记打款可填付款日期。分销商「账目」页签在钱包流水下方另列直充客户的每笔充值及其手续费（`GET /api/reseller/customer-payments`，只含成为其客户之后的充值，不计入分销商钱包流水）。已在 SQLite、MySQL 8.0.46、PostgreSQL 16.15 上跑过充值、冲正与结算测试（无表结构变化） | 全部在 fork 文件：`model/reseller_acquiring_fee.go`（新）、`model/org_topup.go`（`creditOrgTopUp`、`reverseOrgTopUp` 各加一处调用）、`controller/reseller_settlement.go`；`router/api-router.go`（结算路由组加 2 条 `/api/admin/reseller-acquiring-fees`，分销商组加 1 条 `/api/reseller/customer-payments`）、`middleware/access_token_routes.go`（3 条）；前端 `aurora/src/features/reconciliation/finance-settlement.tsx`、`finance-api.ts`、`reseller-console/earnings-tab.tsx`、`reseller-console/customer-payments.tsx`（新）、`organization-console/customers-tab.tsx` | 费用按入账额度（美元）计，不取订单的实付币种金额；上线前已完成的充值不补扣；费用在充值当时即计入「可结算」，可能使其暂时为负 |
| 分销商客户：选填初始金额、导出、按厂商选模型 | 新建预付客户时初始划拨金额可不填（0 即不划拨，不写流水；负数拒绝），之后照常划拨。分销商可导出全部客户为 xlsx（`GET /api/reseller/customers/export`）：每个客户可调用的模型一行一个（模型名、折扣，1 即刊例价），客户自己的列（名称、ID、资金方式、状态、owner 邮箱、成员数、钱包余额、净划拨、调用实付累计 `org_usage_daily.charged_quota`、创建日期）纵向合并；首行冻结。「模型与定价」对话框可按厂商筛选模型（厂商取自 `/api/pricing`，多于一个厂商时才显示），「全选 / 全不选」只作用于当前列出的模型。客户列表多一列「可用模型」：显示该客户可调用的模型数，悬停逐行列出每个模型及分销商给它的折扣（`GET /api/reseller/customers` 每行带 `models: [{name, discount}]`，取客户自己的选择，未选即分销商可分配的全部；1 即刊例价），保存「模型与定价」后刷新。已在 SQLite、MySQL 8.0.46、PostgreSQL 16.15 上跑过相关测试（无表结构变化） | 全部在 fork 文件：`model/reseller.go`（`CreateResellerCustomer`、`ResellerCustomerPaid`、`CustomerCallableModels`）、`controller/reseller.go`（`ExportMyCustomers`、`customersWorkbook`、`customersWithModels`）；`router/api-router.go`（分销商组加 1 条）、`middleware/access_token_routes.go`（1 条）；前端 `aurora/src/features/organization-console/customers-tab.tsx`、`customer-offer-dialog.tsx`、`api.ts` | 导出不分页，一次写出全部客户 |
| 默认厂商归属补充 | 上游按模型名给没有元数据行的模型推断厂商（`defaultVendorRules`），不认识 `dola-*`、`dreamina-*`、`seedance`、`wan2.x/3.x`、`hy3/hy4`、`text-embedding-*` 等名字，这些模型在价格表里没有厂商，分销商「模型与定价」的厂商筛选把它们全归到「其他」。fork 在 `init()` 里向该表追加规则：seedance / seedream / dola-seed / seed-tts → 字节跳动；wan2. / wan3. / qwq / z-image / happyhorse / text-embedding-v → 阿里巴巴；text-embedding-3 / text-embedding-ada → OpenAI；hy3 / hy4 → 腾讯。有元数据行的模型仍以元数据为准 | `model/custom_vendor_rules.go`（新，fork 文件；不改 `model/pricing_default.go`） | 上游若重命名 `defaultVendorRules` 需同步；`ccai-pro`、`mimo-*`、`mj_*` 仍无厂商 |
| 平台为已注册用户开通组织 | 管理员不经申请直接把个人用户开通为企业组织或分销商（`POST /api/admin/organizations` 带 `owner_user_id`；入口：用户列表行菜单「开通组织」，或组织页「新建组织」填用户 ID）。与审批申请走同一段代码（`openOrganizationFor`）：企业 → 该用户成为 owner（`org_accounts`）；分销商 → 该用户成为分销商管理员（`reseller_admins`），价格组固定 default，个人密钥停用。随之处理：该用户同类型的待审批申请记为已通过并关联新组织；该用户以个人身份发起、尚未完成的分销商绑定请求记为撤回。个人余额不动，组织钱包从 0 开始。拒绝：用户不存在或已禁用、已归属某组织（开企业时）、已是分销商管理员（开分销商时）、组织名已占用。此前该接口只写 `owner_user_id`，不建立 owner 关系，也不停用密钥。已在三库上跑过测试（无表结构变化） | 全部在 fork 文件：`model/org_onboarding.go`（`openOrganizationFor`、`settleOpenedOrganization`、`OpenOrganizationForUser`；`ApproveOrgApplication` 改为调用前两者）、`controller/organization_admin.go`（`AdminCreateOrganization`）；前端 `aurora/src/features/organizations-admin/create-org-dialog.tsx`（从 `index.tsx` 拆出，加固定 owner 模式）、`aurora/src/features/users/components/data-table-row-actions.tsx`（`// Fork` 三处：菜单项、状态、对话框） | 不检查订阅、用户分组、BYOK（与审批一致）；企业组织 ↔ 分销商互转、分销商客户转独立企业未做 |
| 厂商标价：图片输出价与带日期的快照 | Google 价格页上按「文字输出价 + 图片输出价」计价的图片模型（`gemini-nano-banana-2.1`、`gemini-3.1-flash-image`、`gemini-3.1-flash-lite-image`、`gemini-3-pro-image`）原先整段跳过，现在入目录：图片输出价存在 `tiers` JSON 的 `image_output`（无表结构变化），同步出的表达式多一项 `img_o * 价`；按张、按分钟或按音频/视频输出计价的模型（TTS、转写、Live、Omni、`gemini-2.5-flash-image`）仍不收。目录解析价对在售模型增加一条：名字以 `-YYYYMMDD`、`-YYYY-MM-DD` 或 `-MMDD` 结尾、自身无标价而去掉日期后的模型有标价时，取该模型的价（字节的 `-YYMMDD` 仍只对字节来源生效）；百度渠道按上游模型名取价时同样适用。对账的应付成本遇到含 `img_o` 的价格时给出区间：小时汇总不区分图片输出与文字输出，下限按全部为文字、上限按全部为图片 | 全部在 fork 文件：`controller/custom_vendor_sources.go`（`customGoogleCellPrices` 多返回图片价、`customGooglePricedPart`）、`controller/custom_vendor_prices.go`（`customVendorTier.ImageOutput`）、`controller/custom_vendor_sync.go`、`controller/custom_vendor_catalog.go`（`resolveCustomVendorPrices`、跳变保护）、`controller/custom_vendor_bytedance.go`（`customSnapshotDate`）、`controller/custom_channel_prices.go`、`model/custom_channel_price.go`（`customChannelCost`） | `img_o` 依赖上游在用量里报告图片输出 token 明细；上游不报时图片输出会按文字输出价计，低于标价 |
| 厂商标价：OpenAI 图片模型 | `gpt-image-2`、`gpt-image-2.5-sunburst/flare`、`gpt-image-2.6-sunburst/flare` 没有可自动读取的价格来源（OpenRouter 不收录，OpenAI 价格页拒绝自动化访问），价格写在代码里随 `openai` 来源入目录：每百万 token 文字输入 5、缓存 1.25、图片输入 8、图片缓存 2、输出 30（2026-11-24 与百度模型服务 BO 价格页、内置 gpt-image 价格核对一致）。图片缓存价存在 `tiers` JSON 的 `image_cache_read`（无表结构变化），表达式多一项 `img_cr * 价`。价格同步对「现行价与厂商标价金额相同、仅写法不同」的模型按现行写法下发，不再列为差异（只比较不含条件分支的表达式）。对账的应付成本遇到含 `img` 的价格时给出区间：下限按输入全部为文字、上限按全部为图片 | 全部在 fork 文件：`controller/custom_vendor_sources.go`（`customOpenAIImageModels`、`customOpenAIImagePrice`）、`controller/custom_vendor_prices.go`（`customVendorTier.ImageCacheRead`）、`controller/custom_vendor_sync.go`（`customSameTokenPrice`）、`controller/custom_vendor_catalog.go`（跳变保护）、`model/custom_channel_price.go`（`customChannelCost`） | 这 5 个价格不会自动更新：OpenAI 调价或出新的 gpt-image 型号时要改 `customOpenAIImageModels`（手填价只有输入/输出/缓存三项，覆盖后会丢掉图片输入价） |
| 百度模型服务（VOD AIGC）对账与进价 | **账单**：新系统（`*.aigc.exp.bcevod.com`、`vod.gz.baidubce.com`）的用量明细只能在控制台导出，没有接口（导出接口 `/v2|v3/aigc/export/submit` 仅老系统北京/香港可用，未接）。对账页「上游账单」的文件上传现在认它的导出：`.zip` 内的 `customer_token_N.csv`（按 token 计费）与 `customer_media_unit_N.csv`（按次/时长计费）逐行流式读取；列 `startTime`（北京时间）、`modelName`、`totalInputTokens`、`totalOutputTokens`、各类 `input*CachedTokens` 之和为缓存输入、`discountedAmount`（折后）为费用、无则 `originalAmount`、`durationSeconds` / `outputCount` 为非 token 用量；按时间聚合的导出（`time_bucket`，不含模型名）给出明确报错，需导出任务明细；压缩包解压上限 2 GB。**多渠道**：同一上游账号按协议拆成多个渠道（OpenAI / Claude / Gemini 各一个）时，上传的账单与所选渠道及「地址主机相同且密钥相同」的其他平台渠道一并比对（`UpstreamAccountChannels`，报告的 `also_channels`），各渠道用各自的模型映射与进价记录；API 拉取的账单（BytePlus、阿里）不变。**进价**：百度的价格表（飞书文档「计费（国际站）」各页）就是各厂商的官方标价，文档内容走飞书的长连接下发、服务端无法直接抓取，所以指向百度模型服务的渠道按上游模型名取厂商价格目录的解析价（手填优先，其次厂商自己的来源），随每日刷新写入 `custom_channel_prices`，对账的「应付成本」即据此计算；不再向这类渠道请求 `/api/pricing`。已在 SQLite、MySQL 8.0.46、PostgreSQL 16.15 上跑过账单比对测试（无表结构变化） | 全部在 fork 文件：`model/reconciliation_bill.go`（`ParseUpstreamBill` 改为流式并支持 zip、`UpstreamAccountChannels`、`CompareUpstreamBill` 增加可变参数 `also`）、`controller/reconciliation.go`（上传处取同账号渠道）、`controller/custom_channel_prices.go`（`customChannelVendorSource` 加百度主机、`customChannelListPriceSource`）；前端 `aurora/src/features/reconciliation/upstream-bill-dialog.tsx`、`api.ts` | 应付成本按厂商标价计，合同折扣不体现（账单费用列是折后价）；账单里的包装模型名（如 `NB`）不会自动对到我方模型名；`totalInputTokens` 是否含缓存输入未经真实账单验证 |
| 站内提醒（铃铛「消息」标签页） | 充值到账、组织成员进出、分销商绑定各步骤等事件写给相关的人，登录后在铃铛里多一个「消息」标签页，未读数并入铃铛红点。每条提醒一行 `custom_notifications`（按收件人逐人写入；内容是 `common.Message` 的 JSON，前端翻译，7 个语言文件都有）。读写接口 `GET /api/user/notifications`（最新 50 条 + 未读数）、`POST /api/user/notifications/read {up_to}`；前端每 60 秒轮询，打开「消息」标签页即标为已读。**谁收到**：本人；「组织管理者」= `org_accounts` 里未停用的 owner/admin，加上分销商的 `reseller_admins`（`NotifyOrgAdmins`，做这件事的人自己不收）；平台管理员 = role ≥ 10（`NotifyPlatformAdmins`）。**事件**：① 充值记录（所有 `LogTypeTopup` 日志：在线支付、补单、兑换码、订阅购买、WonderGate 冲正）原文发给本人，管理员增减余额发给本人；② 成员支付进了组织钱包 → 其他管理者（在支付事务内用嵌套事务/保存点写入，写失败不影响入账）；平台增减组织钱包、分销商划拨/回收额度、渠道撤回付款 → 该组织管理者；③ 成员加入（接受邀请、激活开通的账号、SSO 自动加入、平台挂载）、退出、被移出 → 组织管理者；被加入、被移出、角色变更、被停用/恢复 → 本人；④ 开通组织申请待审 → 平台管理员，通过/拒绝 → 申请人；⑤ 分销商绑定：邀请、申请、给出方案、任一方关闭、客户接受、平台审核结果 → 对方（待平台审核时另发平台管理员）；客户自行离开 → 分销商；分销商终止关系 → 客户组织；佣金打款登记 → 分销商；⑥ 组织钱包为空或成员/工作区预算用尽导致请求被拒 → 组织管理者，上一条未读时不重复写（`NotifyOrgAdminsOnce`）。全部尽力而为：写失败只记日志。未做：邮件/Lark 推送、点击跳转、清理旧提醒 | `model/custom_notification.go`、`controller/custom_notification.go`、`aurora/src/features/notifications/`；事件调用点在 `controller/organization_*.go`、`controller/reseller*.go`、`model/org_topup.go`、`model/org_sso.go`、`service/org_notify.go` | 上游文件只动 4 处：`model/log.go`（`RecordLog` / `RecordTopupLog` 各一段 `// Fork`）、`model/main.go`（迁移列表一行）、`router/api-router.go`（两条路由）、`middleware/access_token_routes.go`（两条规则）；aurora 里跟随上游的 `components/notification-popover.tsx`、`hooks/use-notifications.ts` 各加了带 `Fork` 注释的几行，同步上游后需重新加上 |
| 百度模型服务插件（一期：同步接口；二期：异步视频与语音合成） | 一个供应商插件 `baidu-vod`，绑定在插件渠道类型（61）上，一条渠道同时应答 Chat Completions、Responses、Claude Messages、Gemini 原生和图片请求，密钥一律以 `Authorization: Bearer` 发出。按模型名前缀分家族选上游格式：claude → `/v1/messages`；gemini → `/v1beta/models/{model}:generateContent`（流式走单独的 `:streamGenerateContent?alt=sse` 路由，靠路由顺序先匹配）；gpt 与 glm/deepseek/kimi/qwen → OpenAI 格式（后者在 `/v1/messages` 上直接走百度的 Claude 格式）。`gpt-image*` 的 JSON 图片请求会去掉百度不收的 `response_format`（multipart 的图片编辑不处理）。区域 = 渠道的 Base URL（默认海外新系统 `https://eos-sg.aigc.exp.bcevod.com`）；国内老系统 OpenAI 与 Gemini 前缀不同，用渠道设置「Gemini 格式地址」填 `/v3/chat/gc`。计费沿用宿主的 token 计费，无价格项；进价记录与对账仍按 Base URL 主机名识别。**做不到**：Claude 模型在 `/v1/responses` 和 Gemini 路径上不由本插件应答（没有对应转换器）。**二期**：异步视频与语音合成放在另一个任务插件 `vod-baidu-task`（同为渠道类型 61，国内渠道另建一条绑定它），没有并进 `baidu-vod`：宿主把多个插件同名的模型按插件 key 升序归第一个插件（模型级价格标签、`GetByModel`），同一路径无渠道时也先给第一个插件，而 `baidu-vod` 排在 `doubao`/`hailuo`/`kling`/`vidu` 之前，并进去会夺走这些模型和路径；并且插件一旦有任务部分，`meta.models` 全部成为任务模型，聊天模型会变成任务模型。新插件的 key 特意排在这几家之后，`TestBaiduTaskPluginLeavesSharedModelsToTheirPlugins` 守住这一点。客户端按各厂商自己的路径调用，请求体原样转到百度的前缀，密钥以 `Authorization: Bearer` 发出：Seedance `{新系统}/async/seedance` + Ark 路径；可灵 4.0 / 4.0 Flash / 3.0 Turbo `{新系统}/async/kling/{接口}/{模型}`，查询 `GET /tasks?task_ids=`；可灵其余型号（`model_name` 接口）`{Base URL}/v3/aigc/kl/videos/{text2video|image2video|omni-video}`，带 `X-Response-Format: orion` 才按原厂格式返回；Vidu `/v3/aigc/vd`；PixVerse `/v3/aigc/pv/video/{text|img|transition}/generate`（客户端路径用 PixVerse 官方的 `/openapi/v2/video/...`，`model` 可填 `v5.6` 或清单名 `pixversev5.6`），它没有原厂查询接口，轮询百度统一任务详情 `GET /v3/tasks/{id}`；HappyHorse `/v3/aigc/bailian` + DashScope 路径；MiniMax-H3 / H3-MAX `/v3/aigc/minimax/v2/...`。其余各家都轮询原厂格式的查询接口（返回里有结算要用的用量）。Base URL 默认北京老系统 `https://vod.bj.baidubce.com`，渠道设置「新系统地址」默认 `https://vod.gz.baidubce.com`。**计费**：与厂商插件同名的模型沿用该插件的用量项，模型级价格直接生效（Seedance 按 token × 分辨率 × 是否含参考视频，完成后按 `usage.completion_tokens` 结算；可灵 4.0、v3、v2-6、v2-5-turbo 按资源包单位，按上游回报的扣减结算；Vidu 按时长 × 分辨率；MiniMax-H3 按输出秒、分辨率、输入图片数、输入视频秒）；百度独有的模型按输出秒计（可灵其余型号：分辨率/有无声音/有无参考视频；PixVerse：清晰度/运动模式/有无声音/是否多片段；HappyHorse：720P/1080P；H3-MAX：480P/768P），价格需管理员按百度价格表录入。未给时长的请求按模型最长时长预扣，失败全额退回。**语音合成**：MiniMax `POST /v1/t2a_v2` 原样转到 `{Base URL}/v2/mini/t2a_v2`，同步返回；百度只给了 AK/SK 签名鉴权，签名（bce-auth-v1，签 `host` 与 `x-bce-date`）在插件里用 `utils.hmacSHA256` 计算，渠道密钥要填 `API Key|AccessKey|SecretKey`；按字符计费（汉字计 2），完成后按 `extra_info.usage_characters` 结算。**未做**：`/v1/videos`、`/v1/responses` 等宿主协议与 `/v1/audio/speech`（只有原厂路径）；可灵动作控制、特效、对口型、主体与音色管理；PixVerse 续写、对口型、多主体；MiniMax v1（海螺 2.3/02）、H3 上下文与重生成；Seedance 素材接口与 `draft_task`；异步语音合成、声音复刻与音色设计；`kling-v1` 没有声明（上游测试 `controller/task_plugin_test.go` 注册了模型名 `KLING-V1` 的插件，宿主不允许两个插件的模型名只差大小写）。**连带**：HappyHorse 现在有任务插件按秒计量，阿里价格同步（`customAlibabaVideoExpr`）会为它生成按分辨率的每秒价格，不再跳过。**未对百度发过真实请求**，下列各项只凭文档：统一任务详情的状态值与失败原因字段、`kling-video-o1` / `viduq4` 的实际模型名、PixVerse 多片段开关字段名 `generate_multi_clip_switch`、百度的原厂格式回包是否带用量字段 | `plugins/tasks/baidu-vod/plugin.js`、`plugins/tasks/vod-baidu-task/plugin.js`、`router/baidu_vod_relay_test.go`、`controller/custom_pricing_sync_test.go`（HappyHorse 的期望值） | 上游文件只动 `plugins/builtin_plugins_test.go` 的目录清单断言（登记 `baidu-vod`、`vod-baidu-task` 及其上方一行 fork 注释）；两个插件都不在 `expectedKeys` 里，上游对任务插件的 Responses 协议要求不作用于它们 |
| 百度模型服务插件：视频的 OpenAI 格式（`/v1/videos`） | `vod-baidu-task` 认领 `openai_video` 协议（语音模型除外），客户端可用 OpenAI 视频接口（创建 / 查询 / 取片，JSON 或 multipart）调它的全部视频模型。宿主对同一模型收集所有认领该协议的插件，选中哪条渠道就由该渠道绑定的插件重新解码并执行，所以百度渠道上跑的是本插件自己的解码器。**与厂商插件共用的模型**（4 个 Seedance、kling-4.0 / v2-5-turbo / v2-6 / v3、13 个 Vidu、MiniMax-H3）逐步照搬厂商插件的读法：同样的字段、默认值、上限和拒绝文案，转成厂商自己的请求体后交给原有的原生校验和用量代码；`TestBaiduTaskPluginServesOpenAIVideoAsTheVendorPluginsDo` 对同一请求分别在只有厂商渠道、只有百度渠道、以及两个方向的失败切换下比较上游请求体、创建回复、用量事实、预扣与结算额度、成功和失败时的查询回复、取片内容与退款，全部一致（上游路径只差百度前缀）。**只有本插件有的模型**（PixVerse、HappyHorse、kling-4.0-flash、kling-3.0-turbo、其余 `model_name` 可灵型号、viduq4、MiniMax-H3-MAX）按同厂商插件类推；解码阶段从不拒绝，错误留到 `buildSubmitRequest` 抛出（否则会落到本仓库给 `/v1/videos` 追加的 sora 兜底候选，回 503）。共用模型清单是插件里的常量 `SHARED_VIDEO_MODELS`，与注册表不一致时测试失败。**仍有差异**：构建阶段的拒绝信息带插件名和版本（宿主包装，状态码与句子相同）；不镜像按次计价的旧式倍率（豆包的 `video_input_ratio` 等），等价只对任务用量表达式成立；kling-4.0 的 `metadata.contents` 里带 video 项、以及 `mode` 与 `metadata.mode` 冲突时预扣额度不同（结算相同）。**没做**：语音的 `/v1/audio/speech`——任务插件的宿主协议里没有音频，原生路由只能回 JSON；用转发路由能回音频但宿主按普通 TTS 计量（中文一字算一个字符，百度算两个），要精确按字符计费需在宿主加一个同步的音频协议（`pkg/jsplugin/routing.go` 的 `hostProtocols`、图片路由旁的中间件、`controller/relay.go` 的 `presentTaskSubmission`），属上游代码，未动 | `plugins/tasks/vod-baidu-task/plugin.js`（`meta.protocols`、`protocols.openai_video`、`listArtifacts`、`buildContentRequest`，驱动钩子经 `vendorRequest(ctx)` 读请求；版本 1.1.0）；`router/baidu_vod_relay_test.go`；`plugins/builtin_plugins_test.go` 的 fork 注释一行 | 厂商插件改了 `/v1/videos` 的读法后要同步到本插件，等价测试会报出差异；PixVerse / HappyHorse / 可灵 omni 的图片字段名是类推的，未对百度实测 |
| 百度模型服务插件：补充接口 | `vod-baidu-task` 1.2.0 按百度文档（转写稿在会话临时目录，未入库）补了五类接口，客户端仍走各厂商原生路径：**可灵特效**（模型名 `kling-effects`，`POST/GET /v1/videos/effects`，上游 `/v3/aigc/kl/videos/effects`）按 `effect_scene` 预扣百度标价的积分（208 种，表在插件里；未知特效按最贵的 12），按回报的 `final_unit_deduction` 结算且不超过预扣，回报为 0 或读不到时保留预扣；**PixVerse 续写 / 融合**（`/openapi/v2/video/{extend|fusion}/generate`，模型按百度清单限定），用量沿用原有字段，新增枚举 `operation`（generate / extend / fusion）供融合单独定价；续写按请求的 `duration` 计费，源视频只收 `source_video_url`，拒绝 `video_media_id`（百度媒资 ID 在整个百度账号内共享，否则客户能续写别人的视频）；**MiniMax v1 视频**（`MiniMax-Hailuo-2.3` / `-2.3-Fast` / `-02`，`/v1/video_generation`、`/v1/query/video_generation`、`/v1/files/retrieve`），与海螺插件共用，读法和用量与 hailuo 完全一致，已加入 `SHARED_VIDEO_MODELS` 和等价测试；**MiniMax 异步语音**（`/v1/t2a_async_v2`、`/v1/query/t2a_async_query_v2`，音频经 `/v1/files/retrieve` 取），按发出的文本计 `characters`（中文算 2，上限 5 万），百度创建时估算更高（且不超过文本长度两倍）时按估算结算，`text_file_id` 拒绝；**声音设计**（模型名 `minimax-voice-design`，`/v1/voice_design`）每个声音计 `voices` = 1 加预览文本的 `characters`，百度是在首次用该声音合成时收费、网关看不到，所以在创建时就收。语音类接口只支持 AK/SK 签名，渠道密钥须是三段式。**没做**：可灵对口型和人脸识别（文档没有输出时长上限、状态值和取整规则，无法有界预扣）、声音复刻（`file_id` 来源文档自相矛盾）、`/v1/audio/speech`（用户决定不做） | `plugins/tasks/vod-baidu-task/plugin.js`；`router/baidu_vod_relay_test.go` | 可灵特效的请求体和状态值、MiniMax v1 视频的请求体依据「对齐原厂 / 透传」的文档说法照搬厂商格式；异步语音的客户端路径和回复格式取自 MiniMax 公开接口而非百度文档。续写若百度实际按总时长或默认带音频计费会少收，可用 `operation` 单独提价。声音按百度账号共享：一条渠道的所有客户都能用同一 `voice_id` |
| 百度模型服务插件：Seedance 改由豆包插件服务 | `vod-baidu-task` 1.3.0 去掉 4 个 Seedance 模型及其全部代码：百度新系统的 `/async/seedance` 前缀后面就是方舟原样的路径和 Bearer 鉴权，豆包插件放在「豆包视频」渠道（类型 54）、API 地址填 `https://vod.gz.baidubce.com/async/seedance` 即可，本地对比提交、轮询、用量、预扣与结算、取片和失败退款完全一致，且以后随豆包插件一起更新（例如 `draft_task`）。可灵 4.0、MiniMax-H3、Vidu 本地对比也能走各自厂商插件（Vidu 需请求头覆盖 `Authorization: Bearer {api_key}`，可灵 4.0 在密钥以 `sk-` 开头时会多拼 `/kling` 而失败），但能省的代码很少或有不确定性，仍留在本插件；可灵 `model_name` 接口（厂商插件多拼 `/v1`）和海螺 v1（取片要 `/v1/files/retrieve`，百度没有）厂商插件做不到。2026-11-25 在 dev 用海外密钥实测，百度国内视频节点不认海外密钥（`vod.gz` 回 40100、`vod.bj` 签名失败），线上结论待国内密钥 | `plugins/tasks/vod-baidu-task/plugin.js`；`router/baidu_vod_relay_test.go`（新增豆包插件在类型 54 渠道上走百度前缀的用例） | 已绑定 `vod-baidu-task` 且模型列表含 Seedance 的渠道不再服务这 4 个模型，需另建豆包视频渠道 |
| 百度模型服务插件：按 V2 文档对齐（omni 改走 Interactions、广州 seedream） | 2026-11-27 对照「模型服务 V2（新系统）接入指南」核对 `baidu-vod` 的 12 条 relay 路由，全部一致；补两处缺口，**只动插件层**。① `gemini-omni-flash-preview` 是视频生成模型，走百度 Interactions 接口（新系统 `/v1beta/interactions` 仅同步，文档只有老系统异步形态），从 `baidu-vod` 的 `GEMINI_MODELS` 移除，改由 `vod-baidu-task` 1.4.0 经 `openai_video` 协议接入：提交 `{新系统}/v3/chat/gc/v1beta/interactions`（渠道地址是 `aigc.exp.bcevod.com` 域时拒绝——异步只有老系统文档），轮询统一任务详情 `GET /v3/tasks/{id}`；duration/resolution/图片输入的读法与 vertex-ai 逐字一致（已加入 `SHARED_VIDEO_MODELS`，等价测试守住），计费借用 vertex 的 token 费率表（百度实际 `unitPrice` 未接，按输出时长 × 分辨率档结算）；失败原因读任务详情的 `videoGenerateTaskInfo.errMsg`。② 广州 `doubao-seedream-4-0/-4-5/-5-0-lite/-5-0-pro/-5-5`（无日期后缀，与豆包插件的带日期名不冲突）加入 `baidu-vod` 1.1.0，经已有 `/v1/images/generations` catch-all 路由服务 | `plugins/tasks/baidu-vod/plugin.js`、`plugins/tasks/vod-baidu-task/plugin.js`；`router/baidu_vod_relay_test.go` | 文档矛盾待实测：V2 指南的新加坡行只列 claude/gpt 文本+生图/gemini/kimi（"其余待上线"），与模型清单文档标注的新加坡归属不一致，`vod-sg-chat` 渠道里的 glm/deepseek/qwen 启用前需实测；seedream 名单与生图协议也待广州渠道实测 |
| 任务插件：腾讯 WAND Vega 视频 | `wand-vega-video-1.0-lite` / `wand-vega-video-1.5-lite`，经 New API 类型（60）的上游网关（aigc.gether.net）转售。客户端与上游都走 `/v1/videos`（`openai_video` 协议）：`input`（提示词或 Responses 风格消息数组，内容项只接受文本和图片）、`resolution`、`duration`（4–15 的整数，默认 5）、`ratio`；查询 `GET /v1/videos/{id}`，取片 `/content`。用量事实与上游一致：`tokens`、`seconds`、`input_video_seconds`、`resolution`，1.0-lite 另有 `images`（前 5 张免费，第 6 张起计，每张 15000 tokens），所以上游价格同步给出的 `u("…")` 表达式能存。上游查询结果不带用量，事实全部由请求推出：始终把分辨率和时长（含默认值）显式发给上游；视频输入一律拒绝（上游文档没写参数，输入视频秒数无从计量）；单次最多 32 张输入图；校验放在 `buildSubmitRequest`（放在 decode 阶段会被本仓库给 `/v1/videos` 追加的 sora 兜底候选接走，绕过校验和计费）。不带价格；厂商归属规则加 `wand-vega` → 腾讯 | `plugins/tasks/tencent-wand/plugin.js`（新）；测试 `router/tencent_wand_relay_test.go`（新）；`plugins/builtin_plugins_test.go` 的 fork 键列表加 `tencent-wand`；`model/custom_vendor_rules.go` 加 1 行 | 上游没有这个插件（2026-11-24 查过 `upstream/main`）。渠道要在「上游任务插件」里勾选本插件、模型列表里有这两个名字才会走插件；腾讯自己的接口未接，只对着上游网关的格式写 |
| 混合插件：MuleRouter | 一个插件 `mulerouter` 接入 MuleRouter 全线 15 个模型（类型 61 直连或类型 60 New API 级联）：`carrothub-papaya-1.0` 经 `meta.relay` 转发到 `/vendors/openai/v1/chat/completions`（含 Responses/Claude/Gemini 转换路由，显式限定 `models` 仅该模型，不污染任务模型计价）；14 个异步任务模型（`berry-1.0*`、`wan2.7-i2v-spicy`、`wan2.2-i2v-spicy`、`w2.2-i2v-lora`、`wan-animate`、`flashvsr`、`z-image-spicy*`、`qwen-image-edit-spicy`、`face-swap`、`head-swap`）同时支持原生 `/vendors/:vendor/v1/:model/generation`、`openai_video`、`openai_image` 与 `openai_responses`。严格按各模型规格校验与构造请求体（`flashvsr` 仅发 `video`+`resolution` 且规范 `target_resolution`，`berry-1.0*` `duration: -1` 预扣 30s、含参考视频另加 15s 预扣，并兼容 `pending/processing/completed` 与 `queued/running/succeeded` 两套状态词）。**定价同步、进价与对账**：由于 MuleRouter 无上游 `/api/pricing` 或账单明细拉取接口（仅有需独立 Account Key 的 `/user/billing/balance`），每日厂商目录（`mulerouter` 来源）直接抓取官网 15 个公开 `.md` 文档定价表与文本（剥离 Mintlify 转义 `\$`）、生成带按分辨率/`input_images`/`prompt_extend`（含 `per_request` 提示词改写固定附加费）的任务计费表达式及 `carrothub-papaya-1.0` token 价，同时支持渠道对 `api.mulerouter.ai` 直接同步价格与每日 `custom_channel_prices` 进价记录；上游账单对账（CSV/XLSX 上传）识别 RFC3339 `Z`/带时区时间戳、常见英文列头（`timestamp`/`model_id`/`endpoint`/`prompt_tokens`/`duration`/`images`/`total_cost`/`credits` 等）、`carrothub/`/`mulerouter/` 与 `/vendors/.../v1/<model>/...` 规范化，并在多请求汇总行上按请求次数等比放大 `per_request` 附加费得出应付成本区间 | `plugins/tasks/mulerouter/plugin.js`（新）；测试 `router/mulerouter_relay_test.go`（新）；`plugins/builtin_plugins_test.go` 的 `allKeys` 加 `mulerouter`；`model/custom_vendor_rules.go` 加 `berry-1.` / `carrothub-` / `flashvsr`；定价与对账：`controller/custom_vendor_mulerouter.go`（新）、`custom_vendor_catalog.go`、`custom_vendor_sync.go`、`custom_pricing_sync.go`、`custom_channel_prices.go`、`model/custom_channel_price.go`、`model/reconciliation_bill.go` | 未接 `/user/billing/balance`（该接口需独立 Account Key，而非渠道推理密钥）；`wan-animate`（上限 30s）与 `flashvsr`（上限 120s）请求及 OpenAPI 均未声明输入视频时长，按上限预扣；MuleRouter 无账单拉取接口，对账需在控制台导出 CSV/XLSX 后上传 |
| 混合插件：MioRouter | 一个插件 `miorouter` 接入 MioRouter（`https://api.miorouter.com`，vendor `mtree`）2026-11-17 文档全部 30 个在用模型（排除 8 个 `⚠ 旧版本` 模型；支持类型 61 直连或类型 60 New API 级联）：4 个同步/流式对话模型（`Papaya1.0`、`Quenepa3.8_max`、`deepseek_v4_flash_0731`、`Quenepa_plus_character`）经 `meta.relay`（`converter: "plugin"`/`+plugin` + `nativeResponse: true`）改写体 `model` 为 `mtree/<model>` 并转发到 `/vendors/mtree/<model>/v1/{chat/completions|responses|messages}`（`Quenepa_plus_character` 的 `/v1/responses` 转往 `/v1/chat/completions`，`/v1/messages` 带 `anthropic-version: 2023-06-01`）；26 个异步任务模型（14 视频 + 10 图片 + 2 提示词优化 `Zimage1.0_pro_prompt` / `Berry0.2_pro_prompt`）使用 `{"model":"mtree/<wireModel>","input":{"payload":{...}}}` 格式提交与查询，同时服务自有前缀原生路由 `/miorouter/vendors/mtree/:model/v1/generation`（避免与 `mulerouter` 的 `/vendors/:vendor/v1/:model/generation` 在 Gin radix 树冲突）、`openai_video`、`openai_image` 与 `openai_responses`。`flashvsr` 在插件注册层沿用小写并与上游传线 `Flashvsr` 双向映射以与 `mulerouter` 共存；视频按响应 `usage.total_duration` / `usage.duration` 结算，不把 `duration` 与 `input_video_duration` 相加。同时通过 `pluginDeclaredModels` 让混合插件在渠道自动填模型与拉取模型列表时合并 `meta.models` 与 `meta.relay[].models`。**定价同步、进价与对账**：`custom_vendor_miorouter.go` 收录全 30 个在用模型标准美元定价（含 `deepseek_v4_flash_0731` UTC+8 08:00–22:00 忙闲时分段表达式与 `Quenepa3.8_max` 显式缓存写入 `cc * 2.5`），接通 `miorouter` 厂商目录、渠道直接定价同步、`custom_channel_prices` 每日进价记录，以及 `/vendors/mtree/<model>/v1/...`、`mtree/` 与 `Flashvsr` 账单规范化 | `plugins/tasks/miorouter/plugin.js`（新）；测试 `router/miorouter_relay_test.go`（新）；`plugins/builtin_plugins_test.go` 的 `allKeys` 加 `miorouter`；`model/custom_vendor_rules.go` 追加 10 条前缀规则；`controller/task_plugin.go`、`controller/channel_upstream_update.go` 合并混合插件 `relay` 模型列表；定价与对账：`controller/custom_vendor_miorouter.go`（新）、`custom_vendor_sync.go`、`custom_vendor_catalog.go`、`custom_pricing_sync.go`、`custom_channel_prices.go`、`model/reconciliation_bill.go`、`controller/custom_channel_prices_test.go`、`model/reconciliation_test.go` | `W_animate`（30s）与 `flashvsr`（120s）仍按最大时长预扣、按回报 `duration` 结算；原生路由仅挂 `/miorouter/vendors/mtree/:model/v1/generation`；未接账单拉取接口，对账需控制台导出后上传 |
| UI 主题 | Aurora 第三主题（Crypto Indigo 配色）| `aurora/`；集成点见第 6.1 节 | `aurora/` 位于仓库根，是 `web/default` 的 fork，上游变更不自动同步 |
| 分销商按模型配置上游与详情弹窗 | 管理员编辑分销商时新增「按模型配置（快捷）」视图：按模型聚合所有可用上游渠道，展示供应商档案折扣（`SupplierModel.discount_pct`）、来源/变体/并发/区域/留存性质及模型厂商/计费性质；支持按厂商、性质、选中状态筛选，自动选最低折扣上游与批量加价/设折扣；组织列表页收敛为模型数与折扣区间摘要，点击弹窗查看详情并支持窗口自适应 | `model/custom_reseller_catalog.go`（新）、`controller/custom_reseller_catalog.go`（新）、`controller/custom_reseller_catalog_test.go`（新）；`router/api-router.go`（`// Fork` 加 `/model-upstreams`）、`middleware/access_token_routes.go`（1 条 `user:read`）；前端 `aurora/src/features/organizations-admin/reseller-model-picker.tsx`（新）、`reseller-models-detail-dialog.tsx`（新）、`index.tsx`、`api.ts`、`types.ts` 及 7 个语言 locale 文件 | 仅管理员可见；保存时复用原有 `updateOrganization` 与 `setResellerRouting` 接口，原「按渠道配置（矩阵）」保留为可切换视图 |
| 上游模型与定价周期采集调度 | 将原写死 24 小时的后台刷新升级为可配置周期调度（1/6/12/24 小时），持久化于 `options` 表（`CustomUpstreamSyncConfig` / `CustomUpstreamSyncStatus`，无新增表结构）；单周期依次执行厂商页面/API 价格抓取、渠道进价记录、启用渠道上游模型拉取与供应商档案 `SupplierModel` 自动回填；支持在「上游价格配置」页签查看上次/下次执行时间、各维度变更统计与一键立即全量同步 | `controller/custom_upstream_schedule.go`（新）、`controller/custom_upstream_schedule_test.go`（新）；`controller/custom_vendor_catalog.go`（`StartCustomVendorPriceRefresh` 改为调用 `runCustomUpstreamSyncLoop`、`RegisterCustomVendorPriceRoutes` 加 3 条 `/upstream_schedule*` 路由）；`middleware/access_token_routes.go`（3 条 `option:read`/`option:write`）；前端 `aurora/src/features/system-settings/models/custom-upstream-schedule-card.tsx`（新）、`custom-vendor-price-catalog.tsx` 及 7 个语言 locale 文件 | 仅在主节点运行定时循环；与手动「立即全量同步」共用互斥锁防并发重入 |
| 分销商与客户按模型消费限额/并发/速率限制 | `Organization` 新增 `model_limits` 字段（JSON `{model -> OrgModelLimit}`：日消费限额、月消费限额、最大并发、RPM、TPM，0 表示不限）；平台管理员可在分销商配置中设置（支持批量限额），分销商可在客户「模型与定价」弹窗中为客户设置（显示分销商自身上限参考）；请求经 `middleware/distributor.go` 调用 `service.AcquireOrgModelLimits` 在 Redis / 内存双模式下执行大小写不敏感的双层两阶段校验（先校验消费/TPM 并获取并发槽位，再获取可回滚的 RPM；超限返回 `429`），结算时通过 `OrgUsageDaily` 钩子同步更新 TPM 与消费缓存；更新分销商配置时同时失效组织成员、`reseller_admins` 及下属客户缓存 | `model/custom_org_model_limits.go`（新）、`model/organization.go`（`ModelLimits`、`OrgPayerInfo` 双层加载、`InvalidateOrgPayerCacheForOrg`）、`model/org_usage_daily.go`（`OnOrgUsageRecorded` 钩子）、`service/custom_org_model_limits.go`（新）、`service/custom_org_model_limits_test.go`（新）、`middleware/distributor.go`（1 处 `// Fork` 并发/速率/限额拦截）、`controller/organization_admin.go`、`controller/reseller.go`、`model/custom_reseller_catalog.go`；前端 `aurora/src/components/custom-org-model-limit-fields.tsx`（新）、`organizations-admin/`、`organization-console/customer-offer-dialog.tsx` 及 7 个语言 locale 文件 | 仅 `organizations` 表新增 `model_limits` `text` 列（`AutoMigrate` 自动迁移，目前已在 SQLite 上实测，MySQL/PostgreSQL 待环境验证） |
| 分销商批发折与零售折放宽至 `(0, 2]` | 允许管理员将分销商 `wholesale_ratios`（及联动 `retail_discounts`）设置在 `(0, 2]` 之间（最多两位小数），`> 1.0` 时在前端高亮显示「溢价 +X%」；「按模型配置」的「加价 +X%」对无折扣上游按 `100%` 基准计算 | `model/reseller.go`（`ParseWholesaleRatios`、`MarshalWholesaleRatios`、`ParseRetailDiscounts`、`MarshalRetailDiscounts`）、`service/org_funding.go`、`model/org_usage.go`、`model/org_usage_daily.go`、`controller/organization_admin.go`、`controller/reseller.go`；前端 `aurora/src/components/model-ratio-rows.tsx`、`organizations-admin/`、`organization-console/customer-offer-dialog.tsx` | 全仓所有 `WholesaleRatios` 读取点已统一改用 `ParseWholesaleRatios`，避免 `> 1.0` 被静默过滤 |

### 6.1 aurora — forked theme

`aurora/`（仓库根目录）is a fork of `web/default` (a third selectable website
theme, "aurora", Crypto Indigo palette). 放在仓库根而不是 `web/` 下，是为了与
upstream 的 `web/` workspace 完全解耦——upstream 同步永远不会触碰 aurora 子树。
Upstream changes to `web/default` do NOT flow into aurora automatically — port
them manually when desired.

Aurora's own files never conflict with upstream (separate top-level directory).
Only these additive integration touchpoints need re-merge attention on upstream
sync:

| 文件 | 集成内容 |
|---|---|
| `main.go` | aurora embed 指令 + `ThemeAssets` 字段 |
| `router/web-router.go` | `ThemeAssets` aurora 字段 + `NoRoute` 分支 |
| `common/embed-file-system.go` | `themeAwareFileSystem` 中的第三个 FS |
| `common/constants.go` | `SetTheme` 接受 `"aurora"` |
| `controller/option.go` | `theme.frontend` 保存校验放行 `"aurora"` |
| `Dockerfile` | `builder-aurora` 阶段 + `COPY dist` |
| `.github/workflows/release.yml` | aurora 构建步骤 |
| `web/default/.../system-settings/general/system-info-section.tsx` | 主题选择器中的 aurora 选项 |

**同步 web/default 后的操作**：只需检查上表中的 7 个文件是否因上游改动产生冲突或需要 port，`aurora/` 目录本身不受影响。

---

## 7. Release 与版本号

- `w` 分支的每次合入触发一次 ECR 镜像构建；
- 镜像 tag 用 `w-<short-sha>`，便于回滚；
- 重大改动在 commit message 中明确标注 `[wspn-custom]` 前缀，方便上游同步时甄别。

例：

```
[wspn-custom] feat: integrate WCheckout sandbox payment gateway
[wspn-custom] chore: disable upstream workflow auto-triggers
fix: relay timeout when streaming Claude responses    # 上游 cherry-pick，无前缀
```

---

## 8. 回滚

如果某次上游同步引发线上事故：

```bash
# 立刻把 w 回滚到上一个已知良好的 commit
git checkout w
git reset --hard <last-good-sha>
git push --force-with-lease origin w
```

注意：`force-with-lease` 比 `--force` 安全，会拒绝覆盖他人已推送的 commit。

**事故后必做**：在 `w` 分支顶部用 revert commit 而非 reset，保留事故记录可追溯。

---

## 9. AI 协作约定

当使用 Claude Code、Cursor 等 AI 工具开发本仓库时：

1. **首次会话务必让 AI 读本文件**（`@FORK_SYNC.md`），并明确告知它是 fork 项目；
2. AI 写代码时应优先选择"新建文件"而非"修改既有文件"；
3. 改动到本文件第 5 节列出的"冲突热点文件"时，AI 必须明确说明是"插入式追加"还是"修改既有逻辑"，前者通过、后者需要人工二次确认；
4. AI 不得调用 `git rebase upstream/main`、`git push --force`、`git reset --hard`（除非用户明确要求且二次确认）；
5. AI 提交 commit 时，定制改动使用 `[wspn-custom]` 前缀。

---

## 10. 检查清单

每次 PR / 提交前自查：

- [ ] 仅在文件**末尾**追加内容，未修改上游既有行
- [ ] 新功能代码放在以 `wcheckout`/`wspn`/`custom` 命名的新文件
- [ ] 标识符使用了项目前缀（`WCheckout*` 等）
- [ ] commit message 加了 `[wspn-custom]` 标记
- [ ] 本地 `go build ./...` 和前端 `bun run build` 通过
- [ ] 若改动到第 5 节冲突热点文件，已记录到第 6 节定制改动清单

---

**维护历史**

| 日期 | 修订内容 | 维护者 |
|---|---|---|
| 2026-05-26 | 初稿，定义方案 C 的同步纪律 | Jayke |
| 2026-05-27 | 新增 aurora 主题 fork 说明（第 6 节表格 + 第 6.1 节） | Jayke |
