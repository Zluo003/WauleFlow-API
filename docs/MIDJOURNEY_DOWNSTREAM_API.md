# Midjourney V9 下游 API 对接文档

> 适用对象：接入 `WauleFlow-API` 网关的客户端、后端服务与第三方开发者。  
> 逻辑模型 ID：`midjourney-v9`（兼容别名：`mj-v9`、`midjourney_v9`），展示名：`Midjourney V9`。  
> 协议形态：**纯 JSON 异步任务模式**（提交即返回 `202 Accepted` + `task_id`，通过轮询查询状态，成品强制转存阿里云 OSS）。

---

## 目录

1. [接入概览与架构约定](#1-接入概览与架构约定)
2. [Base URL、鉴权与幂等头](#2-base-url鉴权与幂等头)
3. [全套接口明细](#3-全套接口明细)
   - [3.1 查询可用模型目录](#31-查询可用模型目录)
   - [3.2 垫图输入方案（公网 HTTPS URL 或 OSS 直传三步曲）](#32-垫图输入方案公网-https-url-或-oss-直传三步曲)
   - [3.3 实时询价](#33-实时询价)
   - [3.4 阶段一：提交四宫格生图任务（1K）](#34-阶段一提交四宫格生图任务1k)
   - [3.5 阶段二：提交选图 4K 放大任务](#35-阶段二提交选图-4k-放大任务)
   - [3.6 轮询任务状态与按 `client_task_id` 找回](#36-轮询任务状态与按-client_task_id-找回)
   - [3.7 下载成品图（OSS 302 加速跳转）](#37-下载成品图oss-302-加速跳转)
   - [3.8 取消任务](#38-取消任务)
4. [推荐集成流程与轮询最佳实践](#4-推荐集成流程与轮询最佳实践)
5. [错误响应格式与真实错误码对照表](#5-错误响应格式与真实错误码对照表)
6. [下游接入 Checklist（避坑清单）](#6-下游接入-checklist避坑清单)

---

## 1. 接入概览与架构约定

### 1.1 两阶段出图工作流

`midjourney-v9` 采用与 Midjourney V9 原生能力对齐的两阶段异步流程：

| 阶段 | `action` | 产出规格 | 说明 |
| --- | --- | --- | --- |
| **阶段一：四宫格生图** | `"generate"`（默认） | 1K 四宫格单图（2×2 布局） | 支持纯文生图与最多 10 张通用参考图垫图（无角色区分）；固定由服务端附加 `--v 9`，不传 `--hd`。 |
| **阶段二：一步选图 4K 放大** | `"upscale"` | 4K 单图 | 指定阶段一四宫格的 `source_task_id` 与象限编号 `upscale_index`（`1` 左上、`2` 右上、`3` 左下、`4` 右下），服务端内部自动完成「选单图 → 触发 V9 4K 放大」两段串联，一步交付 4K 成品图。 |

- **多次选图放大**：同一张已完成的四宫格在 **7 天（168 小时）** 有效期内，允许对不同象限（`1..4`）或同一象限多次发起放大；每次放大均作为独立任务计费，完成后会自动把该象限写入源四宫格任务的 `midjourney.upscaled_indices` 数组（升序去重）。
- **成品强制转存 OSS**：服务端统一通过账号代理下载成品字节并转存至阿里云 OSS，**严禁也不支持**直接透传会过期的 Discord CDN 链接。任务详情中 `outputs[].download_url`（以及下载端点 302 目标）均为阿里云 OSS 短期预签名下载链接。
- **完全脱敏**：对外响应仅暴露标准任务状态与脱敏 `midjourney` 元信息，**绝不暴露**任何 Discord 内部 `message_id`、`flags`、`custom_id`、`server_id`、`channel_id`、Token 或上游供应商信息。

### 1.2 纯 JSON 协议红线（`MediaPureJSONGuard`）

`POST /v1/media/tasks` 与 `POST /v1/images/tasks` 在路由层无条件挂载了纯 JSON 守卫中间件 `MediaPureJSONGuard`（当 JSON 请求体的 `model` 命中 `midjourney-v9` 时，`/v1/images/generations`、`/v1/images/edits`、`/v1/images/generations/async`、`/v1/images/edits/async` 同样会进入该守卫；向这些兼容端点发送 `multipart/form-data` 无法被识别为统一图片任务，请勿使用），严格执行「零媒体二进制过网关」红线：

| 拦截条件 | HTTP 状态码 | 返回 `error.code` | 正确做法 |
| --- | --- | --- | --- |
| `Content-Type` 以 `multipart/` 或 `application/octet-stream` 开头 | `415` | `DIRECT_OSS_UPLOAD_REQUIRED` | 改用 `Content-Type: application/json`，参考图传公网 HTTPS URL 或先直传 OSS 再传 `object_key` |
| JSON 请求体超过 **1 MB**（`1,048,576` 字节） | `413` | `MEDIA_JSON_BODY_TOO_LARGE` | 禁止在 JSON 中塞入大体积媒体载荷 |
| JSON 中含长度 **≥ 64 KB**（`65,536` 字节）的内联 `;base64,` 片段 | `413` | `INLINE_BASE64_FORBIDDEN` | 先直传 OSS 获取 `object_key` 或改用公网 HTTPS URL |

> 注意：对于 `midjourney-v9`，即使 `data:...;base64,...` 小于 64 KB，也会在业务校验阶段被 `ValidateMediaAssetRef` 拒绝（`400 INVALID_MEDIA_ASSET_URI`）。请始终使用 **公网 `https://` URL** 或 **OSS `object_key`**。

### 1.3 提示词自动清洗与参数范围

为保证 V9 出图一致性与稳定性，服务端会对阶段一的用户提示词执行**强制参数清洗**：

1. 自动将全角/中文/Unicode 破折号（`—`、`–`、`——`、`－－` 等）归一化为 `--`；
2. 剥离提示词中**所有** `--<flag>` 高级参数及其跟随值（包括 `--v`、`--version`、`--niji`、`--hd`、`--sd`、`--fast`、`--relax`、`--turbo`、`--draft`、`--ar`、`--aspect`、`--c`、`--chaos`、`--s`、`--stylize`、`--w`、`--weird`、`--q`、`--quality`、`--r`、`--repeat`、`--iw`、`--sw`、`--sref`、`--oref`、`--ow`、`--cref`、`--cw`、`--no`、`--seed`、`--raw`、`--thinking`、`--tile`、`--stop`、`--p`、`--profile`、`--style` 等）；
3. 最终仅由服务端安全拼装：`[参考图URL列表] <清洗后提示词> [--ar <ratio>] --v 9`。
   - **画幅比例**：请通过请求字段 `params.ratio`（或扁平 `ratio` / `aspect_ratio`）传入，支持 8 种标准比例：`1:1`、`16:9`、`9:16`、`4:3`、`3:4`、`3:2`、`2:3`、`21:9`；留空或传 `"auto"` 时不附加 `--ar`，按模型默认比例出图。
   - **分辨率与数量**：阶段一仅支持留空 / `"1K"` / `"auto"`，且 `n` 只能省略或为 `1`（传 `"2K"`、`"4K"` 或 `n > 1` 会返回 `400`）。
   - **纯参数提示词**：若提示词只包含 `--*` 参数导致清洗后为空，任务会在执行阶段因 `INVALID_PROMPT` 失败并全额退款；下游应在前端提示用户输入自然语言描述。

### 1.4 号池调度、分组隔离、满并发自动排队与二阶段锁号

- **分组隔离调度（支持独立 `midjourney` 分组）**：
  - **自建分组（如管理员新建的 `midjourney` 专属分组或自定义 `composite` 分组）**：模型目录、选号、Failover 与满并发排队**严格隔离**，仅在显式绑定到该分组的 `midjourney_discord` 账号中调度，绝不串用未分组的全局池账号或其他分组的专属账号。
  - **默认 `yingzo` / `vip` / `svip` 托管分组及无分组 App Key**：调度「绑定了当前托管分组 **或** 未绑定任何分组的全局默认池账号」。同一 MJ 账号可多选同时绑定多个分组并共享其并发上限。
- **阶段一（自动选号 + 满并发排队）**：网关从当前分组可见的健康 `midjourney_discord` 号池中按 `priority ASC` + 同级 `weight` 加权随机自动选号，并在单号遇鉴权/风控/限流错误时透明 Failover 到同组内其他健康账号。**当组内存在健康启用账号但全部达到并发上限（默认单号 3 并发）时，任务不会失败退单**，而是保持 `status: "queued"` 自动入列等待；每当任意任务进入终态释放槽位，网关立即唤醒排队中的任务（并辅以定时 FIFO 扫描兜底）。单任务最大排队等待上限为 **30 分钟**，超时后自动失败并全额退还预扣费用。
- **阶段二（严格锁号 + 源号满并发排队）**：选图放大必须由生成原四宫格的同一 Discord 账号执行，网关**绝不 Failover 换号**（跨自建分组调用时需源任务属于同一分组或源账号也绑定了当前分组，否则返回 `403 MIDJOURNEY_SOURCE_GROUP_MISMATCH`）。若源账号健康启用但当前正满并发，放大任务同样保持 `status: "queued"` 自动等待槽位释放；仅当源账号已被禁用、删除或处于风控冷却期时，才返回失败并全额退款。

### 1.5 按次计费（分组独立定价 / 三档会员价 / 预扣结算闭环）

- 货币口径：人民币（`CNY`），与账户余额 `users.balance` 同口径直扣，按次一口价（1 次 = 1 张，不按实际像素面积浮动，不额外收取参考图费）。
- **两套计费优先级（询价 `Quote`、目录 `pricing_summary`、预冻结 `BalanceHold`、实际结算四处完全一致）**：
  1. **自建独立分组（如 `midjourney` 专属分组或自定义非 `yingzo` 分组）**：优先按该分组配置的图片按次单价 × 生效倍率计费：
     - **阶段一四宫格生图（`action: "generate"`）**：读取分组 `image_price_1k`（未填时回退基准价 `¥0.30`）× 分组生效倍率（`image_rate_independent ? image_rate_multiplier : rate_multiplier`，默认 `1.0`）；
     - **阶段二选图 4K 放大（`action: "upscale"`）**：读取分组 `image_price_4k`（未填时回退基准价 `¥0.60`）× 分组生效倍率；
     - 下单时将分组定价快照写入任务，保证在途任务结算与预冻结金额 100% 一致（不受中途调价影响）。
  2. **默认 `yingzo` / `vip` / `svip` 托管分组及无分组 App Key**：按出资方生效会员等级（`svip > vip > yingzo`）执行定价中心配置的单价（系统默认 1K `¥0.30/次`、4K `¥0.60/次`）。
- 资金闭环：
  1. `CreateTask` 时按实时报价原子预冻结 `hold_amount`（初始租约 30 分钟，排队与运行期间自动顺延，防止正常排队超时误释放）；
  2. 任务 `succeeded` 并完成 OSS 转存后按实际单价结算；
  3. 任务 `failed`、`cancelled` 或超时过期时，**自动全额释放预冻结资金**。

---

## 2. Base URL、鉴权与幂等头

### 2.1 Base URL

- 默认生产网关地址：`https://flow.waule.ai`（自部署环境请替换为实际域名）。

### 2.2 两类端点的鉴权差异（务必注意）

后端路由分为**网关数据面（`/v1/*`）**与**用户控制面（`/api/v1/*`）**两组，鉴权方式与响应格式有所不同：

| 端点分组 | 代表路径 | 鉴权中间件 | 支持的凭证与请求头 | 成功响应格式 |
| --- | --- | --- | --- | --- |
| **网关数据面** | `GET /v1/app/catalog`<br>`POST /v1/media/quote`<br>`POST /v1/media/tasks`<br>`GET /v1/media/tasks*`<br>`POST /v1/media/tasks/:task_id/cancel`<br>`GET /v1/images/*`、`POST /v1/images/*` | `apiKeyAuth` | **API Key**（推荐）：<br>`Authorization: Bearer sk-...`<br>或 `x-api-key: sk-...`<br>或 `x-goog-api-key: sk-...`<br>**同时兼容用户 JWT**：<br>`Authorization: Bearer <user_jwt>` 或 `x-api-key: <user_jwt>` | **裸 JSON 对象**（不套 `{ code, message, data }` 信封） |
| **OSS 直传控制面** | `POST /api/v1/storage/uploads/init`<br>`POST /api/v1/storage/uploads/:session_id/complete` | `jwtAuth` | **仅支持用户登录态 JWT**：<br>`Authorization: Bearer <user_jwt>`<br>（**不支持** API Key `sk-...`） | **标准控制面信封**：<br>`{ "code": 0, "message": "success", "data": { ... } }` |

> **安全与计费注意事项**：
> 1. **禁止在 URL Query 中传 API Key**（`?key=` / `?api_key=`），网关会直接返回 `400 api_key_in_query_deprecated`。
> 2. **余额为 0 时的只读/报价/撤单豁免（`skipBilling`）**：以下目录、报价、任务查询、成品下载与撤单端点即使账号余额耗尽也可正常调用：`GET /v1/models`、`GET /v1/app/catalog`、`POST /v1/media/quote`、`GET /v1/media/tasks`、`GET /v1/media/tasks/:task_id`、`POST /v1/media/tasks/:task_id/cancel`、`GET /v1/images/models`（含 `/images/models`）、`POST /v1/images/quote`（含 `/images/quote`）、`GET /v1/images/tasks`（含 `/images/tasks`）、`GET /v1/images/tasks/:task_id`（含 `/images/tasks/:task_id`）、`GET /v1/images/tasks/:task_id/content`、`GET /v1/images/:task_id/content`（含 `/images/:task_id/content`）、`POST /v1/images/tasks/:task_id/cancel`（含 `/images/tasks/:task_id/cancel`）、`DELETE /v1/images/tasks/:task_id`（含 `/images/tasks/:task_id`）。真正下单创建任务的 `POST /v1/media/tasks`、`POST /v1/images/tasks`、`POST /v1/images/generations*`、`POST /v1/images/edits*` 仍严格校验账户余额。
> 3. 若你的服务仅持有 API Key（无用户 JWT）且需要垫图，请直接将参考图托管在公网 HTTPS 地址（对象存储/CDN）后传 `https://` URL，无需调用 `/api/v1/storage/uploads/*`。

> **独立 `midjourney` 分组接入说明（第三方下游推荐）**：
> 管理员可在管理后台「分组管理」新建平台为 **`Midjourney`** 的专属分组（默认自动开启图片生成权限，可直接配置四宫格生图 1K/次与选图放大 4K/次单价及倍率），在「图片账号管理」添加/编辑 `midjourney_discord` 账号时勾选加入该分组，随后在管理后台侧边栏「API 密钥（`/admin/keys`）」中直接创建并复制绑定该分组（含专属分组）的 API Key（`sk-...`）交付给下游客户端。下游使用该 API Key 调用本文档全套 `/v1/*` 接口即可自动获得**分组专属号池隔离、分组按次定价与独立分组用量统计**。

### 2.3 幂等键与崩溃找回（`Idempotency-Key` / `client_task_id`）

创建任务接口支持严格的按用户维度幂等防重扣：

- **幂等键解析优先级**：
  1. HTTP 请求头 `Idempotency-Key`（推荐，如 UUID 或业务唯一单号）；
  2. 请求体中的 `client_task_id`；
  3. 两者均未传时，服务端自动生成随机幂等键（此时网络超时重试无法幂等去重）。
- **幂等重放行为**：同一用户以相同幂等键重复提交 `POST /v1/media/tasks` 或 `POST /v1/images/tasks`，服务端直接返回已创建任务的信息（`202 Accepted`），**不会重复扣费或重复生图**。
- **崩溃找回**：传入 `client_task_id` 后，即使客户端丢失了服务端返回的 `task_id`，也可调用 `GET /v1/media/tasks?modality=image&client_task_id=<你的ID>` 找回任务与成品。

---

## 3. 全套接口明细

### 3.1 查询可用模型目录

#### A. 统一应用模型目录（推荐）

- **路径**：`GET /v1/app/catalog`
- **鉴权**：API Key 或用户 JWT（余额为 0 也可调用）

```bash
curl -sS "https://flow.waule.ai/v1/app/catalog" \
  -H "Authorization: Bearer sk-your-api-key"
```

响应示例（仅节选 `image_models` 中 `midjourney-v9` 条目）：

```json
{
  "effective_tier": "yingzo",
  "text_models": [],
  "image_models": [
    {
      "id": "midjourney-v9",
      "label": "Midjourney V9",
      "modality": "image",
      "supports_price": true,
      "supports_reference_order": false,
      "supports_retake": false,
      "supports_grid_upscale": true,
      "image_sizes": ["1K"],
      "image_ratios": ["1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "21:9"],
      "mode": ["text", "singleImage", "multiReference"],
      "description": "Midjourney V9 原生文生图与垫图模型，首轮输出 1K 四宫格并支持一键选图 4K 放大",
      "pricing_summary": "四宫格生图(1K): ¥0.30/次 · 选图放大(4K): ¥0.60/次"
    }
  ],
  "video_models": [],
  "audio_models": []
}
```

#### B. 图片模型列表

- **路径**：`GET /v1/images/models`
- **鉴权**：API Key 或用户 JWT（余额为 0 也可调用）

```bash
curl -sS "https://flow.waule.ai/v1/images/models" \
  -H "Authorization: Bearer sk-your-api-key"
```

响应示例：

```json
{
  "object": "list",
  "data": [
    {
      "id": "midjourney-v9",
      "label": "Midjourney V9",
      "modality": "image",
      "supports_price": true,
      "supports_reference_order": false,
      "supports_retake": false,
      "supports_grid_upscale": true,
      "image_sizes": ["1K"],
      "image_ratios": ["1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "21:9"],
      "mode": ["text", "singleImage", "multiReference"],
      "description": "Midjourney V9 原生文生图与垫图模型，首轮输出 1K 四宫格并支持一键选图 4K 放大",
      "pricing_summary": "四宫格生图(1K): ¥0.30/次 · 选图放大(4K): ¥0.60/次"
    }
  ]
}
```

**关键目录字段说明**：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | `string` | 逻辑模型 ID，固定为 `"midjourney-v9"` |
| `label` | `string` | 展示名称 `"Midjourney V9"` |
| `supports_grid_upscale` | `boolean` | 为 `true` 表示该模型支持「首轮四宫格 + 二阶段选图 4K 放大」交互 |
| `image_sizes` | `string[]` | 固定为 `["1K"]`（首轮仅 1K，无需暴露多余分辨率下拉框；放大固定 4K） |
| `image_ratios` | `string[]` | 支持的 8 种画幅比例 |
| `rules` | `array`（省略） | `midjourney-v9` 不下发高级参数表单规则（字段省略） |
| `pricing_summary` | `string` | 按调用方生效会员等级实时生成的中文价格摘要 |

> 仅当管理后台至少存在 1 个启用且可调度（`status = "active"` 且 `schedulable = true`）并绑定了 `midjourney-v9` 的图片账号，且该模型未在定价中心被关闭时，目录才会下发 `midjourney-v9`。

---

### 3.2 垫图输入方案（公网 HTTPS URL 或 OSS 直传三步曲）

阶段一生图支持传入 **0~10 张**参考图（不区分角色），每个条目可以是以下两种形式之一：

#### 方式一：直接传公网 HTTPS URL（推荐纯 API Key 后端服务）

经 `ValidateMediaAssetRef` 严格 SSRF 校验：

- **必须**为公网可访问的 `https://` URL（`http://` 会被拒绝）；
- **严禁**回环地址（`127.0.0.1`、`::1`、`localhost`）、私网 IP（`10.0.0.0/8`、`172.16.0.0/12`、`192.168.0.0/16`）、链路本地地址（`169.254.0.0/16`）与未指定地址；
- **严禁** `asset://`、`data:`、`blob:`、`file://` 等协议；
- 图片需允许公网无鉴权 `GET` 访问（若 Midjourney 端拉取外链失败，网关底层会自动回退上传至 Discord 频道附件重试一次）。

#### 方式二：客户端直传阿里云 OSS 三步曲（需用户 JWT）

> 本组接口挂载于 `/api/v1/storage/uploads/*`，使用 `jwtAuth`（`Authorization: Bearer <user_jwt>`），响应带 `{ "code": 0, "message": "success", "data": ... }` 信封。

**Step 1：初始化直传会话** — `POST /api/v1/storage/uploads/init`

```bash
curl -sS -X POST "https://flow.waule.ai/api/v1/storage/uploads/init" \
  -H "Authorization: Bearer <user_jwt>" \
  -H "Content-Type: application/json" \
  -d '{
    "purpose": "input",
    "filename": "ref.png",
    "mime_type": "image/png",
    "size_bytes": 524288,
    "sha256": "<文件完整内容的 64 位小写十六进制 SHA-256>",
    "head_tail_hash": "<文件首尾块拼接后的 64 位小写十六进制 SHA-256>"
  }'
```

请求字段说明：

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `purpose` | 是 | 固定传 `"input"`（生成 `transit/inputs/...` 前缀；全部合法枚举为 `input` / `relay` / `thumb`，其中任务输入仅接受 `transit/inputs/`、`transit/relay/`、`transit/outputs/`） |
| `filename` | 否 | 原始文件名（用于保留合法安全扩展名，最长 255 字符） |
| `mime_type` | 否 | 文件 MIME 类型，如 `image/png`、`image/jpeg`、`image/webp`（空值默认 `application/octet-stream`） |
| `size_bytes` | 是 | 文件字节大小（必须 `> 0`） |
| `sha256` | 是 | 64 位十六进制 SHA-256（正则 `^[a-fA-F0-9]{64}$`） |
| `head_tail_hash` | 是 | 64 位十六进制哈希（正则 `^[a-fA-F0-9]{64}$`，客户端约定为文件头部与尾部切片拼接后做 SHA-256，用于防侧信道秒传去重） |

响应示例（单次直传 `single` 模式，默认 ≤ 20 MB）：

```json
{
  "code": 0,
  "message": "success",
  "data": {
    "session_id": "upl_3f9e8c1a2b4d4c5e8a7b9c0d1e2f3a4b",
    "object_key": "transit/inputs/2026/12/21/42/8a7b9c0d1e2f3a4b5c6d7e8f9a0b1c2d.png",
    "instant_hit": false,
    "upload_mode": "single",
    "put_url": "https://<bucket>.oss-accelerate.aliyuncs.com/transit/inputs/...",
    "headers": {
      "Content-Type": "image/png"
    },
    "expires_at": "2026-12-21T12:15:00Z",
    "accelerated": true
  }
}
```

> 若 `data.instant_hit == true`，说明命中防侧信道秒传，文件已在 OSS 就绪，**直接跳过 Step 2 与 Step 3**，拿 `data.object_key` 即可提交任务。  
> 若文件大于分片阈值（默认 20 MB），`upload_mode` 为 `"multipart"`，响应返回 `upload_id`、`part_size` 与 `part_urls[]`（每项含 `part_number`、`url`、`headers`），客户端逐片 `PUT` 后收集各分片 `ETag` 在 Step 3 传入 `parts`。

**Step 2：客户端直传字节到 OSS**（零字节经过网关）

```bash
curl -i -X PUT "<data.put_url>" \
  -H "Content-Type: image/png" \
  --data-binary @./ref.png
```

> 严格携带 `data.headers` 中签发的请求头（如 `Content-Type`），**不要**把网关的 `Authorization` JWT/API Key 发给 OSS。记录响应头中的 `ETag`。

**Step 3：确认上传完成** — `POST /api/v1/storage/uploads/:session_id/complete`

```bash
curl -sS -X POST "https://flow.waule.ai/api/v1/storage/uploads/upl_3f9e8c1a2b4d4c5e8a7b9c0d1e2f3a4b/complete" \
  -H "Authorization: Bearer <user_jwt>" \
  -H "Content-Type: application/json" \
  -d '{
    "etag": "<Step 2 响应头 ETag>"
  }'
```

> 分片模式需额外传 `"parts": [{ "part_number": 1, "etag": "..." }, ...]`。

响应示例：

```json
{
  "code": 0,
  "message": "success",
  "data": {
    "object_key": "transit/inputs/2026/12/21/42/8a7b9c0d1e2f3a4b5c6d7e8f9a0b1c2d.png",
    "size_bytes": 524288,
    "sha256": "...",
    "status": "ready"
  }
}
```

拿到 `data.object_key` 后，传入阶段一任务请求的 `input.input_object_keys`（或 `reference_images`）；网关在向 Midjourney 提交时会自动将该 `object_key` 签发为 **2 小时（7200 秒）** 短期预签名 URL。

---

### 3.3 实时询价

- **路径**：
  - `POST /v1/media/quote`（推荐，余额为 0 也可调用）
  - `POST /v1/images/quote`（余额为 0 也可调用，`modality` 可省略，自动补 `"image"`）
- **鉴权**：API Key 或用户 JWT

#### A. 阶段一四宫格生图询价（`action: "generate"`，1K 单次价）

```bash
curl -sS -X POST "https://flow.waule.ai/v1/media/quote" \
  -H "Authorization: Bearer sk-your-api-key" \
  -H "Content-Type: application/json" \
  -d '{
    "modality": "image",
    "action": "generate",
    "model": "midjourney-v9",
    "params": {
      "ratio": "16:9"
    }
  }'
```

响应示例（`200 OK`）：

```json
{
  "currency": "CNY",
  "estimated_cost": 0.3,
  "hold_amount": 0.3,
  "pricing_rule": "按次计费 · 四宫格生图(1K)（¥0.30/次）"
}
```

#### B. 阶段二选图 4K 放大询价（`action: "upscale"`，4K 单次价）

```bash
curl -sS -X POST "https://flow.waule.ai/v1/media/quote" \
  -H "Authorization: Bearer sk-your-api-key" \
  -H "Content-Type: application/json" \
  -d '{
    "modality": "image",
    "action": "upscale",
    "model": "midjourney-v9",
    "params": {
      "source_task_id": "med_0123456789abcdef0123456789abcdef",
      "upscale_index": 2
    }
  }'
```

响应示例（`200 OK`）：

```json
{
  "currency": "CNY",
  "estimated_cost": 0.6,
  "hold_amount": 0.6,
  "pricing_rule": "按次计费 · 选图放大(4K)（¥0.60/次）"
}
```

**询价请求字段说明**：

| 字段 | 位置 | 必填 | 说明 |
| --- | --- | --- | --- |
| `modality` | 顶层 | `/v1/media/quote` 必填 | 固定 `"image"`（调 `/v1/images/quote` 时可省略） |
| `action` | 顶层（兼容 `params.action`） | 否 | `"generate"`（默认）或 `"upscale"`；若 `params.source_task_id` 非空且未传 `action`，也会自动识别为 `"upscale"` |
| `model` | 顶层 | 是 | `"midjourney-v9"` |
| `params.ratio` | `params` | 否 | 阶段一可选，支持 8 种比例或 `"auto"` |
| `params.source_task_id` | `params` | 否 | 阶段二放大询价可选传入 |
| `params.upscale_index` | `params` | 否 | 阶段二放大询价若传则须为 `1..4` 整数 |

---

### 3.4 阶段一：提交四宫格生图任务（1K）

以下入口均可提交阶段一任务（全部受 `MediaPureJSONGuard` 保护，异步返回 `202 Accepted`）：

- **统一入口（推荐）**：`POST /v1/media/tasks`
- **图片扁平入口**：`POST /v1/images/tasks`
- **OpenAI 兼容自动路由**：`POST /v1/images/generations`、`POST /v1/images/edits`、`POST /v1/images/generations/async`、`POST /v1/images/edits/async`（含无 `/v1` 别名；当请求体 `model` 命中 `midjourney-v9` 时自动路由到统一图片任务服务，同样返回 `202 Accepted` 异步任务结构）

#### 示例 1：通过 `POST /v1/media/tasks` 提交纯文生图

```bash
curl -sS -X POST "https://flow.waule.ai/v1/media/tasks" \
  -H "Authorization: Bearer sk-your-api-key" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: mj-gen-20261221-0001" \
  -d '{
    "client_task_id": "biz_grid_0001",
    "modality": "image",
    "action": "generate",
    "model": "midjourney-v9",
    "input": {
      "prompt": "A serene ancient pavilion floating above golden sea of clouds at sunrise, cinematic lighting"
    },
    "params": {
      "ratio": "16:9"
    }
  }'
```

#### 示例 2：通过 `POST /v1/media/tasks` 提交带垫图生图（支持混合公网 HTTPS URL 与 OSS `object_key`）

```bash
curl -sS -X POST "https://flow.waule.ai/v1/media/tasks" \
  -H "Authorization: Bearer sk-your-api-key" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: mj-gen-20261221-0002" \
  -d '{
    "client_task_id": "biz_grid_0002",
    "modality": "image",
    "action": "generate",
    "model": "midjourney-v9",
    "input": {
      "prompt": "cyberpunk rain street with neon reflections, same color palette and composition",
      "input_object_keys": [
        "transit/inputs/2026/12/21/42/8a7b9c0d1e2f3a4b5c6d7e8f9a0b1c2d.png",
        "https://cdn.example.com/public-style-ref.jpg"
      ]
    },
    "params": {
      "ratio": "16:9"
    }
  }'
```

#### 示例 3：通过扁平接口 `POST /v1/images/tasks`（或 `/v1/images/generations`）提交

```bash
curl -sS -X POST "https://flow.waule.ai/v1/images/tasks" \
  -H "Authorization: Bearer sk-your-api-key" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: mj-gen-20261221-0003" \
  -d '{
    "client_task_id": "biz_grid_0003",
    "model": "midjourney-v9",
    "prompt": "minimalist ceramic vase on warm travertine stone, soft studio sunlight",
    "ratio": "3:4",
    "reference_images": [
      "https://cdn.example.com/public-ref.png"
    ]
  }'
```

> 扁平接口字段映射：`reference_images` / `images` / `image_urls` / `image`（支持字符串、字符串数组或 `[{ "url" / "image_url": "..." }]`）均会自动归一化到 `input.input_object_keys`；`aspect_ratio` 归一化到 `params.ratio`；`resolution` / `size` 仅接受留空、`"1K"` 或 `"auto"`。

#### 阶段一创建响应（`202 Accepted`）

```json
{
  "id": "med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5",
  "task_id": "med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5",
  "object": "image.task",
  "client_task_id": "biz_grid_0001",
  "modality": "image",
  "model": "midjourney-v9",
  "status": "queued",
  "estimated_cost": 0.3,
  "hold_amount": 0.3
}
```

**阶段一核心请求字段表（`POST /v1/media/tasks`）**：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `client_task_id` | `string` | 推荐 | 下游业务任务号，用于幂等去重与崩溃找回 |
| `modality` | `string` | 是 | 固定 `"image"` |
| `action` | `string` | 否 | 默认 `"generate"` |
| `model` | `string` | 是 | `"midjourney-v9"`（兼容别名 `mj-v9`、`midjourney_v9`） |
| `input.prompt` | `string` | 是 | 文本描述；服务端会自动过滤全部 `--*` 参数，建议不要手写 MJ 参数 |
| `input.input_object_keys` | `string[]` | 否 | 垫图列表（0~10 张），每项为公网 `https://` URL 或 OSS `transit/*` `object_key` |
| `params.ratio` | `string` | 否 | 画幅比例：`1:1`、`16:9`、`9:16`、`4:3`、`3:4`、`3:2`、`2:3`、`21:9` 或 `"auto"`（留空默认模型输出） |
| `params.size` / `params.resolution` | `string` | 否 | 建议省略；若传仅允许 `"1K"` 或 `"auto"` |
| `params.n` | `int` | 否 | 建议省略；若传必须为 `1` |

---

### 3.5 阶段二：提交选图 4K 放大任务

当阶段一四宫格任务进入 `status: "succeeded"` 且 `midjourney.can_upscale == true` 时，可对其中任意象限（`1..4`）发起一步 4K 放大：

- **象限编号约定**：`1` = 左上、`2` = 右上、`3` = 左下、`4` = 右下。
- **支持入口**：`POST /v1/media/tasks`（推荐）或 `POST /v1/images/tasks`。
- **关键规则**：
  - `action` 必须传 `"upscale"`；
  - 允许 `input` 为 `{}` 或 `prompt` 为空（网关安全审核在空 prompt 下自动放行）；
  - 源四宫格任务必须属于**当前同一用户**、模型为 `midjourney-v9`、状态为 `succeeded`、且未超过 **7 天**有效期；
  - 可对同一四宫格多次对不同（或相同）象限发起放大，系统不锁死只能放大一次。

#### 示例 1：通过 `POST /v1/media/tasks` 提交（推荐）

```bash
curl -sS -X POST "https://flow.waule.ai/v1/media/tasks" \
  -H "Authorization: Bearer sk-your-api-key" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: mj-upscale-20261221-0001-u2" \
  -d '{
    "client_task_id": "biz_upscale_0001_u2",
    "modality": "image",
    "action": "upscale",
    "model": "midjourney-v9",
    "input": {},
    "params": {
      "source_task_id": "med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5",
      "upscale_index": 2
    }
  }'
```

#### 示例 2：通过 `POST /v1/images/tasks` 提交（兼容顶层或 `params` 传参）

```bash
curl -sS -X POST "https://flow.waule.ai/v1/images/tasks" \
  -H "Authorization: Bearer sk-your-api-key" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: mj-upscale-20261221-0001-u4" \
  -d '{
    "client_task_id": "biz_upscale_0001_u4",
    "action": "upscale",
    "model": "midjourney-v9",
    "source_task_id": "med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5",
    "upscale_index": 4
  }'
```

#### 阶段二创建响应（`202 Accepted`）

```json
{
  "id": "med_1a2b3c4d5e6f4789a0b1c2d3e4f5a6b7",
  "task_id": "med_1a2b3c4d5e6f4789a0b1c2d3e4f5a6b7",
  "object": "image.task",
  "client_task_id": "biz_upscale_0001_u2",
  "modality": "image",
  "model": "midjourney-v9",
  "status": "queued",
  "estimated_cost": 0.6,
  "hold_amount": 0.6
}
```

**阶段二核心请求字段表**：

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `modality` | `string` | `/v1/media/tasks` 必填 | `"image"` |
| `action` | `string` | 是 | 固定 `"upscale"` |
| `model` | `string` | 是 | `"midjourney-v9"` |
| `input` | `object` | 否 | 传 `{}` 即可（允许 `prompt` 为空；不需要重传参考图） |
| `params.source_task_id` | `string` | 是 | 阶段一四宫格任务的 `task_id`（扁平 `/v1/images/tasks` 也支持放顶层 `source_task_id`） |
| `params.upscale_index` | `int` | 是 | 目标象限编号，严格限定 `1`、`2`、`3`、`4`（扁平 `/v1/images/tasks` 也支持放顶层 `upscale_index`） |

---

### 3.6 轮询任务状态与按 `client_task_id` 找回

#### A. 查询单个任务

- **路径**：
  - `GET /v1/media/tasks/:task_id`（推荐，余额为 0 也可调用；省略顶层 `data` 字段）
  - `GET /v1/images/tasks/:task_id`（含无 `/v1` 别名 `/images/tasks/:task_id`，余额为 0 也可调用；额外包含 OpenAI 风格 `data: [{ url, size }]`）
- **状态枚举（唯一 5 态）**：
  - 非终态：`queued`（排队中 / 满并发等待中）、`running`（执行中 / 转存中）
  - 终态：`succeeded`（成功）、`failed`（失败，已全额退款）、`cancelled`（已取消，已全额退款）

```bash
curl -sS "https://flow.waule.ai/v1/media/tasks/med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5" \
  -H "Authorization: Bearer sk-your-api-key"
```

##### 1) 排队中（`queued`，含号池满并发自动等待）

```json
{
  "id": "med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5",
  "task_id": "med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5",
  "object": "image.task",
  "client_task_id": "biz_grid_0001",
  "modality": "image",
  "action": "generate",
  "model": "midjourney-v9",
  "status": "queued",
  "progress": 0,
  "outputs": [],
  "estimated_cost": 0.3,
  "hold_amount": 0.3,
  "actual_cost": 0,
  "error": null,
  "created_at": "2026-12-21T12:00:00Z",
  "updated_at": "2026-12-21T12:00:02Z"
}
```

##### 2) 执行中（`running`，含实时 `progress` 0..99）

```json
{
  "id": "med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5",
  "task_id": "med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5",
  "object": "image.task",
  "client_task_id": "biz_grid_0001",
  "modality": "image",
  "action": "generate",
  "model": "midjourney-v9",
  "status": "running",
  "progress": 62,
  "outputs": [],
  "estimated_cost": 0.3,
  "hold_amount": 0.3,
  "actual_cost": 0,
  "error": null,
  "created_at": "2026-12-21T12:00:00Z",
  "started_at": "2026-12-21T12:00:03Z",
  "updated_at": "2026-12-21T12:00:25Z"
}
```

> 当成品下载并向阿里云 OSS 转存时（内部 `persisting` 态），对外依然归一化为 `status: "running"` 且 `progress` 自动推进至 `>= 95`。

##### 3) 阶段一四宫格完成（`succeeded` + `midjourney` 对象）

```json
{
  "id": "med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5",
  "task_id": "med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5",
  "object": "image.task",
  "client_task_id": "biz_grid_0001",
  "modality": "image",
  "action": "generate",
  "model": "midjourney-v9",
  "status": "succeeded",
  "progress": 100,
  "midjourney": {
    "stage": "grid",
    "can_upscale": true,
    "grid_count": 4,
    "upscaled_indices": [2],
    "expires_at": "2026-12-28T12:00:42Z"
  },
  "outputs": [
    {
      "index": 0,
      "object_key": "transit/outputs/2026/12/21/42/med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5-0.png",
      "download_url": "https://<bucket>.oss-accelerate.aliyuncs.com/transit/outputs/...?x-oss-signature=...",
      "mime_type": "image/png",
      "size_bytes": 4192831,
      "sha256": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
      "width": 2048,
      "height": 1152
    }
  ],
  "images": [
    {
      "url": "https://<bucket>.oss-accelerate.aliyuncs.com/transit/outputs/...?x-oss-signature=...",
      "size": "2048x1152"
    }
  ],
  "urls": [
    "https://<bucket>.oss-accelerate.aliyuncs.com/transit/outputs/...?x-oss-signature=..."
  ],
  "usage": {
    "billing_mode": "per_request",
    "output_images": 1,
    "tier_1k_count": 1,
    "currency": "CNY"
  },
  "estimated_cost": 0.3,
  "hold_amount": 0.3,
  "actual_cost": 0.3,
  "error": null,
  "created_at": "2026-12-21T12:00:00Z",
  "started_at": "2026-12-21T12:00:03Z",
  "completed_at": "2026-12-21T12:00:42Z",
  "updated_at": "2026-12-21T12:00:42Z"
}
```

> 注：尚未对任何象限做过放大时，`midjourney.upscaled_indices` 因 `omitempty` 会省略；成功放大过第 2 象限后出现 `"upscaled_indices": [2]`；超过 `expires_at`（7 天）后查询时，`midjourney.can_upscale` 会自动动态变为 `false`。

##### 4) 阶段二 4K 选图放大完成（`succeeded` + `midjourney` 对象）

```json
{
  "id": "med_1a2b3c4d5e6f4789a0b1c2d3e4f5a6b7",
  "task_id": "med_1a2b3c4d5e6f4789a0b1c2d3e4f5a6b7",
  "object": "image.task",
  "client_task_id": "biz_upscale_0001_u2",
  "modality": "image",
  "action": "upscale",
  "model": "midjourney-v9",
  "status": "succeeded",
  "progress": 100,
  "midjourney": {
    "stage": "upscaled",
    "can_upscale": false,
    "source_task_id": "med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5",
    "upscale_index": 2
  },
  "outputs": [
    {
      "index": 0,
      "object_key": "transit/outputs/2026/12/21/42/med_1a2b3c4d5e6f4789a0b1c2d3e4f5a6b7-0.png",
      "download_url": "https://<bucket>.oss-accelerate.aliyuncs.com/transit/outputs/...?x-oss-signature=...",
      "mime_type": "image/png",
      "size_bytes": 16842109,
      "sha256": "...",
      "width": 4096,
      "height": 2304
    }
  ],
  "images": [
    {
      "url": "https://<bucket>.oss-accelerate.aliyuncs.com/transit/outputs/...?x-oss-signature=...",
      "size": "4096x2304"
    }
  ],
  "urls": [
    "https://<bucket>.oss-accelerate.aliyuncs.com/transit/outputs/...?x-oss-signature=..."
  ],
  "usage": {
    "billing_mode": "per_request",
    "output_images": 1,
    "currency": "CNY"
  },
  "estimated_cost": 0.6,
  "hold_amount": 0.6,
  "actual_cost": 0.6,
  "error": null,
  "created_at": "2026-12-21T12:02:00Z",
  "started_at": "2026-12-21T12:02:02Z",
  "completed_at": "2026-12-21T12:02:51Z",
  "updated_at": "2026-12-21T12:02:51Z"
}
```

##### 5) 失败（`failed`）与取消（`cancelled`）

```json
{
  "id": "med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5",
  "task_id": "med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5",
  "object": "image.task",
  "client_task_id": "biz_grid_0001",
  "modality": "image",
  "action": "generate",
  "model": "midjourney-v9",
  "status": "failed",
  "progress": 0,
  "outputs": [],
  "estimated_cost": 0.3,
  "hold_amount": 0.3,
  "actual_cost": 0,
  "error": {
    "code": "PROMPT_MODERATED",
    "message": "prompt was rejected by Midjourney moderation"
  },
  "created_at": "2026-12-21T12:00:00Z",
  "completed_at": "2026-12-21T12:00:08Z",
  "updated_at": "2026-12-21T12:00:08Z"
}
```

> 取消成功时返回 `status: "cancelled"`、`error: null`、`actual_cost: 0`，预冻结金额已自动退回账户余额。

**`midjourney` 脱敏字段表**：

| 字段 | 类型 | 出现阶段 | 说明 |
| --- | --- | --- | --- |
| `stage` | `string` | `grid` / `upscaled` | `"grid"` 表示阶段一四宫格；`"upscaled"` 表示阶段二 4K 放大图 |
| `can_upscale` | `boolean` | 全部 | 首轮四宫格在 7 天有效期内且包含有效选图元数据时为 `true`；超时或已放大任务为 `false` |
| `grid_count` | `int` | `grid` | 固定为 `4` |
| `upscaled_indices` | `int[]` | `grid`（有放大记录时） | 已成功放大过的象限列表，如 `[1, 3]`（升序去重） |
| `expires_at` | `string` | `grid` | RFC3339 格式 UTC 时间戳，表示 7 天选图放大截止时间 |
| `source_task_id` | `string` | `upscaled` | 指向源四宫格的 `task_id` |
| `upscale_index` | `int` | `upscaled` | 本次放大的目标象限（`1..4`） |

#### B. 分页列表与按 `client_task_id` 找回

- **路径**：
  - `GET /v1/media/tasks`（推荐，余额为 0 也可调用；支持 Query：`modality=image`、`client_task_id`、`page`、`page_size` 最大 100）
  - `GET /v1/images/tasks`（余额为 0 也可调用，固定查图片模态；支持 Query：`client_task_id`、`page`、`page_size`）

```bash
curl -sS "https://flow.waule.ai/v1/media/tasks?modality=image&client_task_id=biz_grid_0001&page=1&page_size=20" \
  -H "Authorization: Bearer sk-your-api-key"
```

响应示例（`200 OK`，列表项同样经过 `enrichTaskView` 实时签发 OSS 下行链接）：

```json
{
  "items": [
    {
      "id": "med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5",
      "task_id": "med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5",
      "object": "image.task",
      "client_task_id": "biz_grid_0001",
      "modality": "image",
      "action": "generate",
      "model": "midjourney-v9",
      "status": "succeeded",
      "progress": 100,
      "midjourney": {
        "stage": "grid",
        "can_upscale": true,
        "grid_count": 4,
        "expires_at": "2026-12-28T12:00:42Z"
      },
      "outputs": [
        {
          "index": 0,
          "object_key": "transit/outputs/2026/12/21/42/med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5-0.png",
          "download_url": "https://<bucket>.oss-accelerate.aliyuncs.com/transit/outputs/...?x-oss-signature=...",
          "mime_type": "image/png",
          "size_bytes": 4192831,
          "sha256": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
          "width": 2048,
          "height": 1152
        }
      ],
      "images": [
        {
          "url": "https://<bucket>.oss-accelerate.aliyuncs.com/transit/outputs/...?x-oss-signature=...",
          "size": "2048x1152"
        }
      ],
      "urls": [
        "https://<bucket>.oss-accelerate.aliyuncs.com/transit/outputs/...?x-oss-signature=..."
      ],
      "usage": {
        "billing_mode": "per_request",
        "output_images": 1,
        "tier_1k_count": 1,
        "currency": "CNY"
      },
      "estimated_cost": 0.3,
      "hold_amount": 0.3,
      "actual_cost": 0.3,
      "error": null,
      "created_at": "2026-12-21T12:00:00Z",
      "started_at": "2026-12-21T12:00:03Z",
      "completed_at": "2026-12-21T12:00:42Z",
      "updated_at": "2026-12-21T12:00:42Z"
    }
  ],
  "total": 1,
  "page": 1,
  "page_size": 20
}
```

> 注：若调用 `GET /v1/images/tasks`，响应除 `items` / `total` / `page` / `page_size` 外，还会额外包含 `"object": "list"` 与 `"data": [...]`（与 `items` 等值）。

---

### 3.7 下载成品图（OSS 302 加速跳转）

获取成品图片有两种方式：

1. **方式一（推荐）**：直接下载 `GET /v1/media/tasks/:task_id` 响应中实时签发的 `outputs[0].download_url`（或 `images[0].url`）。每次查询任务详情都会基于 `outputs[i].object_key` 实时签发新的 OSS 下行预签名 URL（默认有效期 **1 小时 / 3600 秒**）。
2. **方式二（302 跳转端点）**：
   - `GET /v1/images/tasks/:task_id/content`（推荐，余额为 0 也可调用；可选查询参数 `?index=0`，默认 `0`）
   - `GET /v1/images/:task_id/content`（余额为 0 也可调用；可选 `?index=0`）
   - > **注意**：网关**没有**注册 `/v1/media/tasks/:task_id/content` 路径，请勿调用该路径。

```bash
# 查看 302 跳转目标（OSS 预签名 URL）
curl -i "https://flow.waule.ai/v1/images/tasks/med_1a2b3c4d5e6f4789a0b1c2d3e4f5a6b7/content?index=0" \
  -H "Authorization: Bearer sk-your-api-key"

# 下载到本地（推荐两步：先取 Location 再无鉴权下载，避免某些 HTTP 客户端把 Authorization 透传给 OSS 导致 400）
OSS_URL=$(curl -sS -o /dev/null -w '%{redirect_url}' \
  "https://flow.waule.ai/v1/images/tasks/med_1a2b3c4d5e6f4789a0b1c2d3e4f5a6b7/content" \
  -H "Authorization: Bearer sk-your-api-key")
curl -sS -o output_4k.png "$OSS_URL"
```

**重要注意事项**：

- **切勿向 OSS 预签名 URL 发送网关 `Authorization` / `x-api-key` 请求头**：阿里云 OSS 收到额外 `Authorization` 头会触发签名冲突报错（HTTP 400/403）。使用自动跟随重定向的 HTTP 客户端时，请确认其跨域 302 会自动剥离 `Authorization` 头，或像上方示例一样先读 `Location` 再裸请求下载。
- **预签名过期刷新**：OSS 下行预签名链接默认有效期 1 小时；如客户端缓存的链接过期，重新调用 `GET /v1/media/tasks/:task_id` 或 `GET /v1/images/tasks/:task_id/content` 即可获取全新有效的下载链接；长期归档请及时拉取转存到你自己的存储中。
- 任务未完成时调用 `/content` 会返回 `409 TASK_NOT_READY`。

---

### 3.8 取消任务

- **路径**：
  - `POST /v1/media/tasks/:task_id/cancel`（推荐，余额为 0 也可调用）
  - `POST /v1/images/tasks/:task_id/cancel`（余额为 0 也可调用）
  - `DELETE /v1/images/tasks/:task_id`（余额为 0 也可调用）
- **行为**：
  - 若任务尚在 `queued` 或 `running`，会通知底层取消事件追踪、将状态置为 `cancelled`、**全额释放预冻结余额**，并立刻唤醒该账号上等待的下一个排队任务；
  - 若任务已处于终态（`succeeded` / `failed` / `cancelled`），接口幂等返回当前任务快照，不再重复撤单或退款。

```bash
curl -sS -X POST "https://flow.waule.ai/v1/media/tasks/med_9c7a1f4b2d8e4a31b6c5d0e1f2a3b4c5/cancel" \
  -H "Authorization: Bearer sk-your-api-key"
```

响应示例（`200 OK`）：`POST /v1/media/tasks/:task_id/cancel` 返回脱敏任务视图（同 `GET /v1/media/tasks/:task_id`，省略顶层 `data`，`status` 为 `"cancelled"`）；`POST /v1/images/tasks/:task_id/cancel` 与 `DELETE /v1/images/tasks/:task_id` 返回同 `GET /v1/images/tasks/:task_id` 的脱敏任务视图。

---

## 4. 推荐集成流程与轮询最佳实践

### 4.1 端到端时序图

```mermaid
sequenceDiagram
    participant Client as 下游客户端/服务
    participant GW as WauleFlow-API 网关
    participant OSS as 阿里云 OSS
    participant MJ as Midjourney V9 号池

    Client->>GW: 1. GET /v1/app/catalog
    GW-->>Client: 返回 midjourney-v9 (supports_grid_upscale=true, 1K, 8 ratios)

    opt 需要本地垫图（持用户 JWT）
        Client->>GW: 2a. POST /api/v1/storage/uploads/init (purpose=input)
        GW-->>Client: 返回 session_id, object_key, put_url (或 instant_hit=true)
        Client->>OSS: 2b. PUT put_url (零字节过网关)
        Client->>GW: 2c. POST /api/v1/storage/uploads/:session_id/complete
        GW-->>Client: 返回 status=ready + object_key
    end

    opt 展示费用确认（可选）
        Client->>GW: 3. POST /v1/media/quote (action=generate, model=midjourney-v9)
        GW-->>Client: 返回 1K 单次报价 (CNY)
    end

    Client->>GW: 4. POST /v1/media/tasks (Idempotency-Key, action=generate)
    GW-->>Client: 202 Accepted (task_id=med_grid, status=queued, 原子预冻结)

    par 后台号池调度
        GW->>MJ: 选号 / 满并发自动 queued 等待，槽位释放立即提交
        MJ-->>GW: 实时推送进度 0..100 + 四宫格完成
        GW->>OSS: 代理下载成品字节并强制转存 OSS
    and 下游轮询
        loop 每 2~3 秒轮询直至终态
            Client->>GW: 5. GET /v1/media/tasks/med_grid
            GW-->>Client: queued / running(progress) / succeeded(outputs + midjourney.stage=grid)
        end
    end

    Client->>OSS: 6. 裸 GET outputs[0].download_url 展示四宫格（不带网关 Authorization）

    Note over Client: 用户选择第 2 象限点击「选图放大 4K」

    opt 展示放大费用确认（可选）
        Client->>GW: 7. POST /v1/media/quote (action=upscale, source_task_id=med_grid, upscale_index=2)
        GW-->>Client: 返回 4K 单次报价 (CNY)
    end

    Client->>GW: 8. POST /v1/media/tasks (action=upscale, input={}, params={source_task_id, upscale_index:2})
    GW-->>Client: 202 Accepted (task_id=med_up2, status=queued, 锁定原账号并预冻结)

    par 后台锁号两段串联放大
        GW->>MJ: 同号执行 U2 → 4K Upscale（源号满并发则 queued 等待，绝不换号）
        MJ-->>GW: 实时进度 + 4K 大图完成
        GW->>OSS: 强制转存 4K 大图至 OSS，并更新 med_grid.upscaled_indices=[2]
    and 下游轮询
        loop 每 2~3 秒轮询直至终态
            Client->>GW: 9. GET /v1/media/tasks/med_up2
            GW-->>Client: running(progress) / succeeded(outputs + midjourney.stage=upscaled)
        end
    end

    Client->>OSS: 10. 裸 GET outputs[0].download_url 获取 4K 成品图
```

### 4.2 轮询与重试最佳实践

1. **轮询间隔**：
   - 提交后等待 **2 秒**发起首次轮询；
   - `queued` / `running` 期间保持 **2~3 秒**固定间隔（网关侧异步任务状态均来自本地内存与 PG，无上游高频消耗）；若连续长时间 `queued`（高峰排队期），可平滑退避至 **5 秒**。
2. **轮询容错**：
   - 若轮询遇到网络抖动、`429` 或 `5xx`，按指数退避重试轮询，**绝不要因此重新提交 `POST /v1/media/tasks`**；
   - 若提交 `POST /v1/media/tasks` 本身遭遇网络超时未收到响应，请携带**同一个 `Idempotency-Key`**重试，或先用 `GET /v1/media/tasks?modality=image&client_task_id=<ID>` 确认是否已建单。
3. **进度展示**：
   - `status == "queued"`：展示「排队中，等待空闲画师槽位…」；
   - `status == "running"` 且 `progress > 0`：展示「生成中 XX%」/「正在选图放大至 4K XX%」；
   - `status == "running"` 且 `progress >= 95`：可提示「正在转存高清成图…」。
4. **超时保护**：
   - 正常阶段一出图约 20~60 秒，阶段二 4K 放大约 30~90 秒；但遇到全池满并发排队时可能持续数分钟（服务端排队上限 30 分钟）。请勿在客户端设置过短（如 60 秒）就强制判失败，如需放弃请显式调用 `POST /v1/media/tasks/:task_id/cancel` 触发即时退款。

---

## 5. 错误响应格式与真实错误码对照表

### 5.1 网关错误响应格式

`/v1/*` 存在三种来自不同层的真实错误响应结构：

1. **业务接口错误（`writeGatewayErr`，占绝大多数业务校验与状态错误）**：顶层 `code` 为数字 HTTP 状态码，字符串错误码位于 `reason` 与 `error.code`：

```json
{
  "code": 400,
  "reason": "MIDJOURNEY_GRID_EXPIRED",
  "message": "source Midjourney grid task has exceeded the 7-day upscale window",
  "error": {
    "type": "MIDJOURNEY_GRID_EXPIRED",
    "code": "MIDJOURNEY_GRID_EXPIRED",
    "message": "source Midjourney grid task has exceeded the 7-day upscale window"
  }
}
```

2. **纯 JSON 守卫错误（`MediaPureJSONGuard`，413 / 415）**：

```json
{
  "error": {
    "type": "unsupported_media_type",
    "code": "DIRECT_OSS_UPLOAD_REQUIRED",
    "message": "multipart/binary upload to gateway is forbidden; upload directly to OSS via /api/v1/storage/uploads/init and pass object_key in JSON"
  }
}
```

3. **鉴权与余额拦截错误（`apiKeyAuth` 中间件 `AbortWithError`，400 / 401 / 403）**：顶层 `code` 直接为字符串错误码：

```json
{
  "code": "INSUFFICIENT_BALANCE",
  "message": "Insufficient account balance"
}
```

> 推荐下游统一按 `body?.error?.code ?? body?.reason ?? (typeof body?.code === "string" ? body.code : undefined) ?? body?.error?.type` 提取稳定错误码。

### 5.2 同步 HTTP 错误码表（调用接口时直接返回）

| HTTP 状态码 | 错误码 (`code` / `reason`) | 触发原因 | 下游处理建议 |
| --- | --- | --- | --- |
| `400` | `INVALID_REQUEST` | JSON 语法错误或字段类型不匹配 | 检查请求体 JSON 格式与字段类型 |
| `400` | `api_key_in_query_deprecated` | 通过 `?key=` 或 `?api_key=` 传递 API Key | 改用 `Authorization: Bearer` 或 `x-api-key` 请求头 |
| `400` | `INVALID_MODALITY` / `MODEL_REQUIRED` | `modality` 非 `image`/`video`/`audio` 或缺少 `model` | 固定传 `modality: "image"`, `model: "midjourney-v9"` |
| `400` | `PROMPT_REQUIRED` | 阶段一生图 `prompt` 为空 | 提示用户输入非空提示词 |
| `400` | `INVALID_RESOLUTION` | 阶段一传了非 `1K`/`auto` 的分辨率（如 `2K`/`4K`） | 阶段一省略 `size`/`resolution` 或固定传 `"1K"` |
| `400` | `INVALID_RATIO` | `ratio` 不在支持的 8 种比例内 | 限定为 `1:1`、`16:9`、`9:16`、`4:3`、`3:4`、`3:2`、`2:3`、`21:9` 或 `auto` |
| `400` | `INVALID_IMAGE_COUNT` | `n` 不为 `1` | 省略 `n` 或固定传 `1` |
| `400` | `LAYER_NOT_SUPPORTED` | 对 `midjourney-v9` 开启了 `layer: true` | 移除 `layer` 参数 |
| `400` | `TOO_MANY_REFERENCE_IMAGES` | 参考图超过 10 张 | 限制最多 10 张参考图 |
| `400` | `INVALID_MEDIA_ASSET_URI` | 参考图含 `asset://`、`data:`、`blob:` 等不支持协议 | 改为公网 `https://` URL 或 OSS `object_key` |
| `400` | `INVALID_MEDIA_URL` | 参考图 URL 非 `https://` 或命中私网/回环 SSRF 拦截 | 使用公网可访问的 `https://` 图片地址 |
| `400` | `INVALID_OBJECT_KEY` | OSS `object_key` 不在 `transit/inputs/`、`transit/relay/`、`transit/outputs/` 前缀下 | 通过 `/api/v1/storage/uploads/init` (`purpose: "input"`) 获取合法 Key |
| `400` | `UNSUPPORTED_ACTION` | 对不支持四宫格放大的模型传了 `action: "upscale"` | 仅对 `supports_grid_upscale: true` 的模型调用放大 |
| `400` | `SOURCE_TASK_ID_REQUIRED` | `action: "upscale"` 缺少 `params.source_task_id` | 传入阶段一四宫格的 `task_id` |
| `400` | `INVALID_UPSCALE_INDEX` | `params.upscale_index` 缺失或不在 `1..4` | 传整数 `1`、`2`、`3` 或 `4` |
| `400` | `MIDJOURNEY_SOURCE_TASK_NOT_FOUND` | 源任务不存在或不属于当前用户 | 核对 `source_task_id` 与当前凭证归属 |
| `400` | `MIDJOURNEY_SOURCE_MODEL_MISMATCH` | 源任务不是 `midjourney-v9` 图片任务 | 仅支持对 `midjourney-v9` 四宫格放大 |
| `400` | `MIDJOURNEY_SOURCE_NOT_READY` | 源四宫格任务尚未 `succeeded` | 等待阶段一完成后再发起放大 |
| `400` | `MIDJOURNEY_SOURCE_NOT_GRID` | 尝试对已经放大过的单图任务二次放大 | 必须指向阶段一四宫格任务的 `task_id` |
| `400` | `MIDJOURNEY_SOURCE_UNAVAILABLE` | 源任务缺少账号绑定记录 | 不可恢复，需重新生图 |
| `400` | `MIDJOURNEY_GRID_EXPIRED` | 源四宫格已超过 7 天选图放大有效期 | 禁用该四宫格放大入口，引导用户重新生成 |
| `400` | `MIDJOURNEY_SOURCE_METADATA_MISSING` | 源任务缺少目标象限的内部按钮元数据 | 不可放大，隐藏放大入口 |
| `400` | `INVALID_OUTPUT_INDEX` | `/content?index=N` 的 `index` 非法或越界 | `midjourney-v9` 固定传 `index=0` 或省略 |
| `400` | `INSUFFICIENT_BALANCE` | 账户可用余额不足以覆盖本次预冻结金额 | 提示用户充值后重试 |
| `401` | `API_KEY_REQUIRED` / `INVALID_API_KEY` / `API_KEY_DISABLED` / `UNAUTHORIZED` | API Key / JWT 缺失、无效、被禁用或已过期 | 检查凭证并重新登录/更换 Key |
| `403` | `INSUFFICIENT_BALANCE` | 鉴权中间件检测到账户余额 ≤ 0 | 提示用户充值（仍可调用 `skipBilling` 端点查历史任务与撤单） |
| `403` | `IMAGE_GENERATION_DISABLED` | API Key 所属分组未开启图片生成权限（`allow_image_generation = false`） | 在管理后台为该分组开启图片生成权限，或换用 `midjourney` 专属分组 Key |
| `403` | `MIDJOURNEY_SOURCE_GROUP_MISMATCH` | 自建分组 API Key 尝试放大由其他分组专属账号生成的四宫格 | 使用生成原四宫格时的同一分组 API Key 发起放大 |
| `403` | `PROMPT_BLOCKED` | 提示词触发网关内容安全审核拦截 | 提示用户修改提示词，不自动重试 |
| `404` | `MODEL_NOT_ALLOWED` | 分组启用了模型白名单且未包含 `midjourney-v9` | 在分组模型白名单中放行 `midjourney-v9` |
| `404` | `MODEL_DISABLED` | `midjourney-v9` 在管理后台定价中心被关闭 | 刷新 `/v1/app/catalog` 隐藏该模型 |
| `404` | `MEDIA_TASK_NOT_FOUND` | 任务不存在或不属于当前用户 | 检查 `task_id` |
| `404` | `MEDIA_OUTPUT_NOT_FOUND` | 任务成品不存在或下载地址不可用 | 检查任务状态 |
| `409` | `TASK_NOT_READY` | 任务尚未 `succeeded` 时请求 `/content` 下载 | 等待轮询 `succeeded` 后再下载 |
| `413` | `MEDIA_JSON_BODY_TOO_LARGE` | 纯 JSON 请求体超过 1 MB | 移除大载荷，改用 OSS `object_key` |
| `413` | `INLINE_BASE64_FORBIDDEN` | JSON 中包含 ≥ 64 KB 的 `;base64,` | 改用 OSS 直传或公网 HTTPS URL |
| `415` | `DIRECT_OSS_UPLOAD_REQUIRED` | 发送了 `multipart/form-data` 或二进制流 | 改为 `application/json` |

### 5.3 异步任务终态失败码表（`status: "failed"`，已自动全额退款）

| `error.code` | 含义 | 下游处理建议 |
| --- | --- | --- |
| `IMAGE_NO_AVAILABLE_ACCOUNT` | 当前号池中没有任何健康可用账号（全部禁用、删除或处于冷却期） | 提示「当前服务繁忙，请稍后重试」，通知运维检查号池 |
| `IMAGE_QUEUE_TIMEOUT` | 排队等待空闲并发槽位超过 30 分钟上限 | 提示排队超时已退款，引导用户稍后重提交 |
| `MIDJOURNEY_SOURCE_ACCOUNT_UNAVAILABLE` / `MIDJOURNEY_SOURCE_ACCOUNT_DISABLED` / `MIDJOURNEY_SOURCE_ACCOUNT_COOLDOWN` | 阶段二锁号对应的源 Discord 账号已删除、被禁用或正在风控冷却（绝不换号） | `COOLDOWN` 可稍后重试；`DISABLED`/`UNAVAILABLE` 提示需重新生图 |
| `INVALID_PROMPT` / `INVALID_UPSTREAM_PARAMETERS` | 提示词清洗 `--*` 后为空或上游拒绝参数 | 提示用户补充自然语言提示词后重新提交 |
| `PROMPT_MODERATED` | 提示词被 Midjourney 内容审核拦截 | 提示用户修改敏感描述，不要自动重试 |
| `MIDJOURNEY_TASK_LOST` | 网关重启导致内存态任务追踪丢失 | 已全额退款，可安全引导用户重新提交 |
| `MIDJOURNEY_GENERATION_FAILED` / `IMAGE_GENERATION_FAILED` | 上游生成超时、执行失败或触发风控中止 | 已全额退款，可提示用户重试 |
| `IMAGE_PERSIST_FAILED` / `OSS_PUT_OUTPUT_FAILED` | 成品下载或转存 OSS 失败（经多次重试仍失败） | 已全额退款，可重试 |
| `PREPARE_INPUT_FAILED` | 参考图 OSS 预签名或 URL 校验失败 | 检查参考图是否存在/可公网访问 |
| `IMAGE_UPSTREAM_UNAVAILABLE` | 所有候选账号提交均失败 | 已全额退款，稍后重试 |
| `HOLD_EXPIRED` | 任务长时间未终结被余额冻结巡检超时回收 | 已全额退款，重新提交 |

---

## 6. 下游接入 Checklist（避坑清单）

- [ ] **目录识别**：根据 `GET /v1/app/catalog` 中 `image_models[].supports_grid_upscale === true` 识别 `midjourney-v9`，隐藏多余分辨率选择器（不要硬塞 `2K`）与高级参数表单，仅展示 8 种 `image_ratios`（可附默认/自动）。
- [ ] **纯 JSON 提交**：所有 `/v1/media/tasks`、`/v1/images/tasks` 请求均使用 `Content-Type: application/json`，绝不发送 `multipart/form-data` 或内联 `data:...;base64,...`。
- [ ] **区分两类鉴权**：`/v1/*` 网关接口使用 API Key（或用户 JWT），`/api/v1/storage/uploads/*` OSS 直传控制面**仅使用用户 JWT**；纯 API Key 后端服务垫图直接传公网 `https://` URL。
- [ ] **强制传幂等键**：每次建单均生成唯一 `Idempotency-Key`（与 `client_task_id`），网络超时重试复用同一幂等键，防止重复扣费。
- [ ] **正确处理满并发排队**：`status: "queued"` 是高峰期正常排队状态（非错误），持续轮询即可；请勿在 1 分钟内草率前端判超时。
- [ ] **阶段二放大要点**：传 `action: "upscale"`、`input: {}`（不要把原提示词或原参考图再传一遍）、`params: { source_task_id, upscale_index }`（`1..4`）；发放大前检查 `midjourney.can_upscale === true` 且未超过 `expires_at`（7 天）。
- [ ] **支持多次选图**：放大完成后保留原四宫格记录（如历史列表中），允许用户切回四宫格继续放大其余象限；结合 `midjourney.upscaled_indices` 展示已放大标记。
- [ ] **不要调用不存在的下载路径**：成品下载直接拉取 `outputs[0].download_url`（或调 `GET /v1/images/tasks/:task_id/content`），不要调用 `/v1/media/tasks/:task_id/content`。
- [ ] **下载 OSS 链接不带网关 Token**：向阿里云 OSS 预签名 URL 发起 `GET`（以及直传 `PUT`）时，**切勿附带**网关的 `Authorization` / `x-api-key` 头。
- [ ] **提示词引导**：提示用户通过画幅控件选择比例，无需在提示词里写 `--v`、`--ar`、`--hd`、`--fast` 等参数（写进去也会被网关自动剥离）。
