# Skillberth — CONTEXT

Skillberth 是一个本地 Agent Skills 管理小工具：以一个可自定义路径的 git 仓库（**hub**）为唯一真源，通过 per-skill symlink 把技能「借给」`~/.agents/skills`、`~/.claude/skills`、`~/.codex/skills` 与 `~/.gemini/config/skills`。它提供丝滑、轻量、毫秒响应的 TUI，以及一个复用同一 Go 引擎的 Tauri 2 桌面应用（`skillsend ui` 也可在浏览器打开同一界面）。TUI 与桌面界面共享 Skills / Targets / Hub 三个视图及同一套 core 语义：浏览、切换、更新、收编、搜索、编辑 Upstream、hub 仓库同步与过时检查都能在面板内完成；TUI 另有 `o` 编辑器入口。

**产品以桌面端为主，TUI 保留常用操作。** Skillberth 管理本地 Hub，沿用 `npx skills` / `gh skill` 的 registry 和版本解析。已知 Git URL 可以在 Hub 页整仓导入（ADR-0006）。桌面端和 WebUI 另有 Discover 页，可离线浏览静态索引、管理订阅、预览并导入选定的 Skill（ADR-0010）。v0.4.0 支持从指定公开 HTTPS 仓库或已有 Upstream 浏览同仓 Skill，逐项审阅后多选导入。TUI 也能管理导入后的 Skill。

## 词汇表

输出中提到这些概念时，必须使用下面的术语，不要漂移到同义词。

- **Hub（真源）**：唯一存放 skill 实体文件夹的 git 仓库。路径可自定义（每台机器可在配置中指向不同路径，如新机器上 `git clone` 后指向新路径）。
- **Skill**：一个含 `SKILL.md` 的文件夹（Agent Skills 格式，见 agentskills.io）。
- **Target**：链接目的地目录。固定四个：`~/.agents/skills`、`~/.claude/skills`、`~/.codex/skills` 与 `~/.gemini/config/skills`。
- **Link（直链）**：`target/<skill> → hub/<skill>` 的单跳 symlink。**启用 = 链接存在；禁用 = 链接不存在**。不做链式链接、不做整目录链接。
- **外部条目（Foreign entry）**：target 目录中不指向 hub 内某个 skill 的链接或实体目录（含解析进 hub 但不落在 skill 目录的罕见链接），如 `deveco-cli`。工具只显示、永不改动。
- **收编（Adopt）**：把外部实体 skill 目录移入 hub 并在原位建直链的**显式一次性操作**。可确认单项或同一来源的多项，批量收编遇错停止，保留已完成项。
- **Upstream**：第三方 skill 的来源 git URL，记录在该 skill 的元数据中；更新时逐个 fast-forward pull。
- **Clone 导入**：用户在 Hub 页给出明确 Git URL 后触发的显式操作。仓库先 clone 到暂存目录，确认含可识别 Skill 后剥离内层 `.git`、导入 hub 并记录 Upstream。
- **索引源（Catalog）**：托管在静态 URL 或 Git 仓库的只读 Skill 精选清单，用于发现可信 Skill；订阅配置记录在 hub 根的 `feeds.toml`，缓存存放在 hub 之外。
- **子路径导入**：从发现结果中显式触发，仅提取上游仓库的指定 `path`（含 `skills/<name>` 等深层子目录）写入 hub 并记录 Upstream；导入与启用分开确认。批量操作按项保留已完成的结果。
- **个人整理**：桌面和 WebUI 中按 Hub 和 Skill 相对路径保存的收藏、单个自定义分组与标签。与来源分组独立，不更改 Skill 文件或 Upstream。
- **场景（Profile）**：指定 Skill 与 Target 组合的直链目标状态。未指定的组合保持原状，只有审阅并确认应用后才修改链接。场景和个人整理保存在本机，实际启用状态始终由扫描判定。见[场景设计](docs/profiles-plan.md)。

## 不变量（invariants）

1. Skill 实体只存在于 hub；工具绝不把实体复制进 target。
2. 真实目录只通过**用户显式触发的操作**被改动（收编时移动目录，Clone 导入或子路径导入时创建目录，更新时替换目录，确认删除 Skill 时先备份再移除 Hub 实体和对应 Target 链接，恢复时重建原目录和直链，确认删除备份时仅移除选定的备份）；除此之外工具只增删 symlink，永不创建、删除、移动或修改真实目录。链接删除的确认分两档：开关（space）对解析到 hub 的链接直接生效——这是切换的核心交互，可逐项切换或按来源整组切换指定 Target；**x 删除非本工具创建的链接**（外部链接、断链）必须逐个确认。
3. 不主动迁移、重写或「修复」既有链接（包括既有的链式链接 `claude → agents → my_dev`）；一切变更由用户显式触发。
4. 「已启用」的判定 = 链接解析（任意跳数）最终指向 hub 内部。
5. 批量更新和普通单项更新只做 fast-forward，本地有改动时跳过。仅单项预览后显式二次确认的强制同步可覆盖本地目录。导入、更新、删除和恢复均不自动提交。

## 关键决策

见 `docs/adr/`：0001 范围、0002 技术栈、0003 链接模型、0004 真源与更新语义、0005 全功能面板、0006 Clone 导入、0007 Tauri 桌面壳、0008 Skillberth 显示品牌、0009 单项强制同步与删除、0010 静态索引发现与子路径导入。
