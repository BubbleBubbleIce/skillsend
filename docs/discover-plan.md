# Skillberth v0.3.0 版本计划与实现

2026-12-27 更新 · [v0.3.0 发布说明](https://github.com/BubbleBubbleIce/skillsend/releases/tag/v0.3.0) · [ADR-0010](adr/0010-skill-discovery.md)

## 1. 目标与范围

**让桌面用户从发现一个 Skill 到把它放入 Hub，全程可以在应用中完成。** v0.2.0 的整仓导入要求先知道 Git 地址，且只识别仓库根目录和直接子目录。许多集合仓库把 Skill 放在更深的位置，用户又常常只想试用其中一个。v0.3.0 优先解决这两个问题，同时沿用既有更新、审阅、备份和 Target 管理功能。

| 顺序 | 要解决的问题 | 验收条件 |
| --- | --- | --- |
| 1. 找到 | 不清楚从何查找 Skill | 初次打开可浏览内置清单。搜索、筛选和重新扫描不会发出外部请求。 |
| 2. 审阅 | 不知道会导入哪些文件 | 预览显示真实来源、子路径、提交、文件大小、脚本提示和原文。取消或失败不写入 Hub。 |
| 3. 导入 | 只需要集合中的一个目录 | 仅写入选定 Skill 和上游记录。索引或提交变化时重新预览，遇到冲突不覆盖。 |
| 4. 管理 | 导入后需要启用、审阅和更新 | 从成功提示跳转 Skills 或 Hub。既有 TUI 也能管理导入结果。 |

保留 Go 引擎和 Tauri 桌面壳。系统托盘与应用自更新单独评估，尤其是签名、分发和升级验证。

### 首版范围（Phase 1 / MVP）

- `core` 新增单 Skill 子路径导入（支持集合仓内任意 `SKILL.md` 目录，如 `skills/<name>`）。
- 定义静态只读索引源（Catalog）格式、默认内置精选索引、Hub 根 `feeds.toml` 订阅配置与本地缓存。
- Desktop / WebUI（`webui/`）新增 `Discover` 视图：浏览已缓存索引、本地关键词与标签/来源/状态筛选、显式刷新、远程预览 `SKILL.md` 与文件清单、显式导入到 Hub。

### 明确不在首版范围内

- TUI 新增 Discover 视图。终端先保留原有操作。
- 开放社区搜索（GitHub API / `skills.sh` 等，留作 Phase 3 可选 Provider）。
- 已信任 Upstream 集合仓的「同仓发现」（Phase 2）。
- 中心化服务端、账号/点赞/评论、自动定时刷新、版本依赖解析、自动创建 Target Link 或自动 `git commit`。

## 2. 当前实现依据

| 位置 | 当前行为及复用/扩展方式 |
| :--- | :--- |
| [`core/clone.go`](../core/clone.go) | `CloneIntoHub` 整仓 clone 且仅扫描根目录或直接子目录；作为冲突检测与暂存目录落盘参考，不改变其既有整仓语义 |
| [`core/update.go`](../core/update.go) | 已有 `UpstreamBatch` 与 `materialize(ctx, cache, head, meta.Path, tmp)`，可直接复用以提取上游任意子路径 |
| [`core/upstream.go`](../core/upstream.go) | `UpstreamBatch.repositoryCtx` 负责单次操作内去重拉取 bare clone 并共享失败 |
| [`core/git.go`](../core/git.go) | `ensureBareClone` 将上游裸仓缓存在 `filepath.Join(os.UserCacheDir(), "skillsend", "upstreams")`；Discover 缓存沿用同级目录 `discover` |
| [`core/manifest.go`](../core/manifest.go) | `Manifest` 对应 Hub 根 `skillsend.toml`，`SkillMeta` 已有 `Source / Ref / Path / Synced / Tree`；保持职责不变，仅记录单 Skill 的 Upstream 元数据 |
| [`core/scan.go`](../core/scan.go) | `Scan` 保持纯本地、无网络；`scanHubSkills` 扫描 Hub 顶层及下一层，叶子名全局唯一 |
| [`webui/server.go`](../webui/server.go) | 回环服务、`s.mu` 串行写锁、严格 CSP（`connect-src 'self'`）；所有外部拉取由 Go 服务端发起 |
| [`core/catalog.go`](../core/catalog.go) | 从 Hub 根读取可选的 `feeds.toml`，解析内置与自定义索引，刷新和缓存独立于扫描 |
| [`core/import.go`](../core/import.go) | 预览和导入复用同一套目录校验、Git 快照提取与文件检查 |

## 3. 索引源格式与订阅配置

### 3.1 `feeds.toml` 订阅配置

在 Hub 根目录使用独立文件 `feeds.toml`（随 Hub 跨机器同步，文件缺失视为未添加自定义订阅）：

```toml
[[feeds]]
name = "team"
url = "https://example.com/skills-catalog.json"
enabled = true
```

- [内置索引](../core/catalog.json)随应用更新，收录 [Anthropic](https://github.com/anthropics/skills/tree/main/skills) 和 [OpenAI](https://github.com/openai/skills/tree/main/skills/.curated) 各 4 个 Skill 的元数据。需要关闭时，在首个 `[[feeds]]` 之前写入 `builtin = false`。
- 每个启用的订阅须有唯一的非空名称，保留名为 `builtin`。省略 `enabled` 默认启用。URL 指向 HTTP(S) 静态 JSON 文件，建议使用可信 HTTPS 地址。若索引存放在 Git 仓库，使用对应文件的原始内容 URL。不要把凭据写入随 Hub 同步的配置。

### 3.2 索引文件 Schema（JSON）

```json
{
  "version": 1,
  "name": "skillberth-curated",
  "updatedAt": "2026-12-18T00:00:00Z",
  "skills": [
    {
      "id": "anthropics/skills/webapp-testing",
      "name": "webapp-testing",
      "description": "使用 Playwright 测试本地 Web 应用。",
      "curatedNote": "适合需要复现界面交互和采集截图的任务。",
      "tags": ["前端", "测试"],
      "source": "https://github.com/anthropics/skills",
      "ref": "main",
      "path": "skills/webapp-testing",
      "author": "Anthropic"
    }
  ]
}
```

每个条目的 `id` 必填且在该源内唯一。

- `version` 不支持时拒绝加载并给出可读错误，不影响其他索引源。
- `name` 必须为合法单段目录名（不含 `/`、`\`、`.`、`..`）。
- `source` 仅允许 `https://`、`http://`，拒绝内嵌凭据、查询参数、URL 片段、SSH 和本地路径。
- `path` 允许为空（表示仓库根目录）；非空时必须通过 `fs.ValidPath` 且不为 `.`。

### 3.3 本地缓存

- 路径：`filepath.Join(os.UserCacheDir(), "skillsend", "discover")`，按索引源 URL 哈希存储原始索引文件与元数据（`fetchedAt`、`etag`、`lastError`）。
- 仅在用户显式点击「刷新」时发起网络请求；单源失败不覆盖其旧缓存，并在界面内联提示失败原因。
- HTTP 拉取设置连接/总超时（15 秒）与响应体上限（2 MiB），支持 `ETag` / `If-None-Match` 减少重复下载。

## 4. 预览与单 Skill 导入

1. 客户端用索引条目的 `key` 选择 Skill。服务端按当前缓存重新匹配整条元数据。同一 ID 换了地址、子路径或分支后，旧的选择自动失效。
2. 用户点击预览才联网。首次预览会在 Hub 外缓存整个 Git 裸仓，后续按需 fetch。克隆在临时目录完成后才放入缓存，避免并发首次预览读到半成品。
3. `PreviewRemoteSkill` 用 Git 解析分支、标签或提交，提取指定目录。原文按纯文本展示，`SKILL.md` 限 1 MiB。拒绝符号链接、特殊文件与嵌套 `.git`。文件清单标出大小、脚本和非 Markdown 文件。脚本识别依据扩展名、可执行位或 `scripts/` 路径，无法证明内容安全。
4. 确认导入后，`ImportSkill` 核对预览时的完整提交 SHA。检查目标路径、已存在的同名 Skill 和残留上游记录。先暂存选定目录和清单，再移动到 Hub。清单发布失败时撤回新目录。
5. `skillsend.toml` 记录 `source/ref/path/synced/tree`，导入后支持预览和更新。没有自动创建链接、执行第三方脚本或提交 Git 的步骤。

## 5. 本地接口

沿用回环服务和现有 POST 请求头校验。前端不直接请求外部网址。所有联网操作都由用户触发，支持取消。

| 方法与路径 | 请求 | 行为 |
| --- | --- | --- |
| `GET /api/discover` | 无 | 只读内置索引、缓存和 Hub，返回来源与条目。 |
| `POST /api/discover/refresh` | `{}` | 只刷新启用的自定义订阅。单独防止重复刷新，不占用 Hub 写锁。 |
| `POST /api/discover/preview` | `{key}` | 预览上游并返回 `head`、原文、文件清单与大小，不占用 Hub 写锁。 |
| `POST /api/discover/import` | `{key, head}` | 串行写入，返回导入路径 `rel`、提示与本地状态。 |

同名且上游地址、子路径和引用均匹配的 Skill 标为 `installed`，附带本地路径与启用状态。其他同名目录、文件、Skill 或上游记录标为 `conflict`，其余为 `available`。

## 6. 验证与后续版本

- `go test -race ./...` 覆盖目录校验、缓存回退、并发克隆、提交变化、同名冲突、回滚、后续更新和接口权限。
- `node --test webui/discover.test.mjs` 覆盖本地组合筛选、来源失败提示、远端文本转义和导入按钮状态。
- 桌面验收使用临时 Hub，分别检查 900×560、1000×650 和宽屏，确认预览提示可见、导入后可跳转、离线时保留旧索引。
- 后续优先评估界面内管理订阅与从已知上游发现同仓 Skill。开放市场检索和 TUI 的发现入口视实际使用需求再定。
