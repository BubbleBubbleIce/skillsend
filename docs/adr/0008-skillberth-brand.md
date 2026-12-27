# ADR-0008: 显示品牌改为 Skillberth

日期：2026-12-18 · 状态：已接受

## 背景

`Skillsend` 更像“发送 Skill”，没有体现这个工具最独特的地方：一个本地真源、一处收藏、通过 per-skill 直链交给多个 Agent。用户希望换一个名字和一个更好看的图标。可选的 `SkillDeck`、`SkillLoom`、`SkillPress`、`SkillFold` 等名字已经被同类工具使用，`Skillberth` 在 GitHub、npm 与常见域名上未发现同类 Skill 管理工具。

## 决策

- 产品显示名改为 **Skillberth**，定位语为 *A berth for every skill*。图标采用深蓝底色、叠放的技能卡片和白色四角星，橙色前卡呼应界面主色。字标保留衬线体。
- **只迁移显示层**：网页与 Tauri 窗口字标、TUI 标题、应用/窗口名称、应用图标、README 与 ADR 文案。
- **保留旧 slug**：CLI 命令 `skillsend`、Go module 与 GitHub 仓库路径、`~/.config/skillsend/`、`skillsend.toml`、缓存目录、`X-Skillsend-Request`、localStorage key 与 `SKILLSEND_FLAVOR` 暂不改变。这些是安装路径、数据格式和网络协议的一部分；改名会破坏旧安装、配置与现有 `go install` 路径，应该与 GitHub 仓库改名和迁移方案一起做。

## 后果

用户会看到 Skillberth 的产品名与图标，但命令行仍是 `skillsend`（例如 `skillsend ui`）。README 在顶部明确说明这个兼容边界。若之后把仓库与命令也改为 `skillberth`，需要单独设计旧配置迁移，并保证已发布二进制与现有链接不失效。
