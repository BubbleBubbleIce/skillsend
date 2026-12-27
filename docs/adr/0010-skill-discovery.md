# ADR-0010: 通过静态索引源发现、预览并导入单个 Skill

日期：2026-12-18 · 状态：已接受（修订 ADR-0001，扩展 ADR-0006）

## 背景

ADR-0001 与 ADR-0006 把 Skillberth 收口在「本地库管理器 + 已知 Git URL 的 Clone 导入」。在实际使用中，用户仍需要低摩擦地发现**好用且可信**的新 Skill，同时遇到两个现实痛点：

1. 直接做全网搜索或接入中心化市场会引入后端运维、账号体系或 API 限流，且信噪比低；Skill 本质是给 Agent 执行的指令与脚本，相比 star 数，来源可信度、推荐理由与导入前阅读 `SKILL.md` 更重要。
2. 现有 `CloneIntoHub` 会整仓导入且只扫描根目录或直接子目录，而社区常见的集合仓库常把 Skill 放在 `skills/<name>/SKILL.md`。用户发现 1 个好 Skill 时，往往只想导入这 1 个，而不是把整个仓库全部放入 Hub。

## 决策

1. **只读静态索引源（Catalog）**：首版仅支持静态精选索引（托管在 Git 仓库或静态 HTTP/HTTPS URL 的 JSON/TOML 文件，类似 Homebrew Tap），内置 1 份默认精选索引，并允许用户追加个人或团队索引源。不自建中心化服务端、不做账号/评论系统、不做版本解析，也不调用 `npx skills` 或 `gh skill`。
2. **订阅随 Hub（`feeds.toml`），缓存留本地**：索引源订阅配置写入 Hub 根目录的独立文件 `feeds.toml`，随仓库跨机器同步；既有的 `skillsend.toml` 继续只记录单 Skill 的 Upstream 同步状态（遵循 ADR-0008 的兼容边界，也让手工编辑的订阅清单与自动更新的同步元数据分离）。拉取到的索引缓存存放在 Hub 之外的 `os.UserCacheDir()/skillsend/discover/`（与 `core/git.go` 中 `upstreams` 缓存保持一致），绝不污染 Hub 工作区。
3. **显式网络与离线优先**：索引刷新与远程预览均为用户显式触发的异步操作，绝不放进本地 `Scan()` 路径。离线时仍可浏览已缓存索引，并保持既有本地视图的毫秒响应。
4. **导入前先预览**：用户必须可在写入 Hub 前预览远程 `SKILL.md` 原文与目录文件清单，并明确标识非 Markdown 文件（如脚本文件），降低误装不可信 Skill 的风险。
5. **单 Skill 子路径导入**：在 `core` 中新增按 `source / ref / path` 导入单个 Skill 的能力，复用既有 `ensureBareClone`、`UpstreamBatch`、`materialize` 与 `DirSignature`。导入后以普通目录写入 Hub，并在 `skillsend.toml` 记录 `source/ref/path/synced/tree`，立即进入现有的过时检查、fast-forward 更新、diff 预览与删除备份流程。
6. **保守的默认写入语义**：导入默认只创建 Hub 实体与 Upstream 记录，**不自动创建 Target 的 Link**，也**不自动 `git commit`**；同名或目录冲突时直接拒绝，不覆盖已有内容。
7. **Desktop / WebUI 先行，Go 后端统一代理网络**：首版在 `webui/`（Desktop 与浏览器界面）新增 `Discover` 视图，TUI 后续复用同一套 `core` 契约跟进。所有外部 HTTP/Git 请求均由 Go 引擎发起，保持 `webui` 既有的严格 CSP（`connect-src 'self'`），前端不直连外网。

## 考虑过的其他方案

- **首版直接接入 GitHub / 开放社区目录搜索（如 `skills.sh`）**：覆盖面广，但信噪比低、易撞限流且引入外部平台耦合。留作后续可选扩展层，不作为首版基线。
- **把订阅配置合并进 `skillsend.toml` 或 `~/.config/skillsend/config.toml`**：合并进 `skillsend.toml` 会把人工维护的订阅清单和随更新频繁改写的 Upstream 元数据混在一起，且沿用旧 `skillsend` slug；放进 `config.toml` 则无法随 Hub 跨机器同步。最终选择 Hub 根目录下的独立文件 `feeds.toml`。
- **TUI 与 Desktop 同步上线**：Discover 强依赖筛选浏览与长文阅读，Desktop 体验更合适；先用 Desktop 跑通 `core` 契约可减少双端返工，再按需补齐 TUI。
- **调用 `npx skills` / `gh skill` 作为底层**：会引入外部运行时依赖并破坏 Hub 唯一真源与既有的导入/冲突语义。拒绝。

## 后果

- Hub 根目录新增可选的 `feeds.toml`；`skillsend.toml` 职责保持不变（仅记录 Skill 的 Upstream 元数据）。
- 集合仓深层子路径（如 `skills/<name>/SKILL.md`）可单点导入并独立跟踪更新，同时保留 Hub 最多两层的既有扫描布局。
- 静态索引的质量与时效依赖索引维护者；后续可在不破坏 `core` 契约的前提下增量叠加「已信任 Upstream 同仓发现」与可选开放搜索源。
