# Skill 发现（Discover）设计方案

日期：2026-12-18

状态：待实现（决策见 [ADR-0010](adr/0010-skill-discovery.md)）

## 1. 目标与范围

让用户在 Skillberth 内浏览可信、好用的 Skill，在写入 Hub 前先阅读 `SKILL.md` 与目录结构，并能从单个仓库或集合仓库中精准导入 1 个 Skill。

### 首版范围（Phase 1 / MVP）

- `core` 新增单 Skill 子路径导入（支持集合仓内任意 `SKILL.md` 目录，如 `skills/<name>`）。
- 定义静态只读索引源（Catalog）格式、默认内置精选索引、Hub 根 `feeds.toml` 订阅配置与本地缓存。
- Desktop / WebUI（`webui/`）新增 `Discover` 视图：浏览已缓存索引、本地关键词与标签/来源/状态筛选、显式刷新、远程预览 `SKILL.md` 与文件清单、显式导入到 Hub。

### 明确不在首版范围内

- TUI 侧 `Discover` 视图（Phase 2 复用同一套 `core` 契约补齐）。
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
| `core/feeds.go`（新增） | 读写 Hub 根 `feeds.toml`，管理 `[[feeds]]` 订阅列表；文件缺失时视为无额外订阅 |

## 3. 索引源格式与订阅配置

### 3.1 `feeds.toml` 订阅配置

在 Hub 根目录使用独立文件 `feeds.toml`（随 Hub 跨机器同步，文件缺失视为未添加自定义订阅）：

```toml
[[feeds]]
name = "team"
url = "https://example.com/skills-catalog.json"
enabled = true
```

- 未配置 `[[feeds]]` 时仍自动包含 1 份内置默认精选索引（`builtin`，可单独禁用）。
- 内置默认索引在无法联网时可先展示随二进制打包的初始快照（待确认：默认索引的托管 URL 与初始收录清单）。

### 3.2 索引文件 Schema（JSON）

```json
{
  "version": 1,
  "name": "skillberth-curated",
  "updatedAt": "2026-12-18T00:00:00Z",
  "skills": [
    {
      "id": "anthropics/skills/pdf",
      "name": "pdf",
      "description": "Extract text/tables, merge, split, and fill PDF files.",
      "curatedNote": "官方维护，表格提取与表单填写稳定。",
      "tags": ["document", "pdf", "official"],
      "source": "https://github.com/anthropics/skills",
      "ref": "main",
      "path": "skills/pdf",
      "author": "anthropics",
      "license": "Apache-2.0",
      "updatedAt": "2026-11-20",
      "featured": true
    }
  ]
}
```

校验规则：
- `version` 不支持时拒绝加载并给出可读错误，不影响其他索引源。
- `name` 必须为合法单段目录名（不含 `/`、`\`、`.`、`..`）。
- `source` 仅允许 `https://`、`http://`（或明确支持的 `git@` / `ssh://` Git URL，拒绝本地 `file://` 与任意路径）。
- `path` 允许为空（表示仓库根目录）；非空时必须通过 `fs.ValidPath` 且不为 `.`。

### 3.3 本地缓存

- 路径：`filepath.Join(os.UserCacheDir(), "skillsend", "discover")`，按索引源 URL 哈希存储原始索引文件与元数据（`fetchedAt`、`etag`、`lastError`）。
- 仅在用户显式点击「刷新」时发起网络请求；单源失败不覆盖其旧缓存，并在界面内联提示失败原因。
- HTTP 拉取设置连接/总超时（如 15s）与响应体上限（如 2 MiB），支持 `ETag` / `If-None-Match` 减少重复下载。

## 4. 单 Skill 子路径导入

在 `core` 中新增 `ImportSkill(ctx context.Context, hub string, req ImportSkillRequest) (ImportResult, error)`：

```go
type ImportSkillRequest struct {
    Source string // Git URL
    Ref    string // 分支、tag 或 commit；空表示默认分支
    Path   string // 上游子目录，空表示仓库根目录
    Name   string // 期望写入 Hub 的目录名；空时取 path 末段或仓库名
}
```

执行步骤：
1. 校验 `Source`、`Path`、`Name`；检查 Hub 目标目录 `hub/<name>` 不存在。
2. 扫描 `scanHubSkills(hub)`，若已存在同名叶子 Skill，返回 `ErrConflict`（不覆盖）。
3. 通过 `ensureBareClone` 拉取上游缓存并解析 `Ref` 对应 `head` commit。
4. 在 Hub 下创建临时目录（如 `.skillsend-import-*`），调用 `materialize(ctx, cache, head, req.Path, tmp)` 提取目标子路径。
5. 校验 `tmp/SKILL.md` 存在；若缺失则清理并返回 `ErrInvalidSkill`。
6. 计算 `DirSignature(tmp)`，加载 `Manifest` 并写入 `SkillMeta{Source, Ref, Path, Synced: head, Tree: sig}`。
7. 确保不含 `.git` 目录后原子 `os.Rename(tmp, dest)`，再保存 `skillsend.toml`（保存失败时回滚移除 `dest`）。
8. **不自动创建 Target Link，不自动 `git commit`**。

## 5. 预览与轻量安全提示

在 `core` 中新增 `PreviewRemoteSkill(ctx, source, ref, path)`：
- 复用 `ensureBareClone` + `resolveUpstreamHead` + 临时目录 `materialize`（或 `git show` / `git ls-tree` 直接读取，避免大仓库反复落盘）。
- 返回：
  - `head`（实际预览的 commit SHA，导入时可展示/核对）
  - `name`、`description`、`body`（复用 `ParseFrontmatter` / `ReadSkillMD` 逻辑，限制 `SKILL.md` 大小上限）
  - `files`：相对路径与字节数列表，标注 `isScript`（如 `.sh`、`.bash`、`.zsh`、`.py`、`.js`、`.ts`、`.rb`、`.ps1` 或位于 `scripts/` 下的文件）
  - `totalFiles`、`totalBytes`
- 预览与 Hub 无关，不写入任何 Hub 文件，也不获取 `s.mu` 写锁。

## 6. 本地 API 与 Desktop / WebUI 交互

### 6.1 HTTP 接口（`webui/`）

沿用现有回环校验、JSON 响应与错误映射：

| 方法与路径 | 锁 | 说明 |
| :--- | :--- | :--- |
| `GET /api/discover` | 只读 | 返回所有已启用索引源的缓存状态与合并后的条目列表（附带本地 `status`: `available` / `installed` / `conflict` 及匹配到的 Hub 相对路径/启用状态） |
| `POST /api/discover/refresh` | 只读（内部按源并发或串行 + 独立锁） | 显式刷新全部或指定索引源，返回最新 `feeds` 状态与失败信息 |
| `GET /api/discover/preview?source=...&ref=...&path=...` | 只读 | 拉取并返回远程 `SKILL.md`、目录文件清单与脚本标记 |
| `POST /api/discover/import` | `s.mu` | 调用 `ImportSkill` 导入单个 Skill 到 Hub，返回导入结果与刷新后的本地状态 |

### 6.2 `Discover` 视图交互

- 导航栏在 `Skills / Targets / Hub` 旁新增 `Discover`。
- **顶部工具栏**：关键词搜索（即时过滤本地缓存，匹配 `name`、`description`、`curatedNote`、`tags`、`author`，不发网络请求）、来源筛选、状态筛选（全部 / 未安装 / 已在 Hub）、标签筛选、「刷新索引」按钮（显示上次更新时间）。
- **主列表**：卡片展示名称、来源徽章（如 `精选` / 订阅源名）、`curatedNote` 或描述、标签、更新日期、本地状态标签。
- **详情抽屉/侧栏**：
  - 点击条目后先显示元信息与加载态，异步请求 `/api/discover/preview` 渲染 `SKILL.md`。
  - 展示文件数、总大小与目录清单；存在脚本文件时显示醒目提示条。
  - 主按钮「导入到 Hub」（已在 Hub 或同名冲突时禁用并说明原因）；辅助链接「在浏览器打开 Upstream」。
- **导入完成**：Toast 提示成功，条目状态切为「已在 Hub」，提供跳转 `Skills` 页启用或去 `Hub` 页审阅 diff 的入口。

## 7. 验证与后续阶段

### 首版验证要点

- `core` 单元测试：
  - 索引 JSON 解析与非法 `version` / `name` / `source` / `path` 校验。
  - 离线/单源刷新失败时保留旧缓存并返回错误。
  - `ImportSkill` 正常导入（根目录、两层子目录 `skills/foo`、自定义 `Name`）、缺失 `SKILL.md`、目录冲突、同名叶子 Skill 冲突、保存 `Manifest` 失败回滚。
  - 导入后与现有 `Scan`、`PreviewUpstreamUpdate`、`SyncSkill` 闭环兼容。
  - `PreviewRemoteSkill` 脚本标记与 `context.Context` 取消。
- `webui` 测试：4 个新端点的只读/并发锁、参数校验、状态合并（`available` / `installed` / `conflict`）及 CSP 未放宽。
- 回归：`go test ./...` 全部通过；确认 `Scan()` 在未刷新情况下不触发任何网络调用。

### 后续演进

- **Phase 2**：UI 管理 `feeds.toml` 中的自定义 `[[feeds]]`；「已信任 Upstream 同仓发现」；TUI 补齐 `Discover` 视图。
- **Phase 3**：可选接入外部开放搜索 Provider（GitHub / 开放社区目录），并补充外链/权限等提示。
