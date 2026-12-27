# ADR-0001: 只做本地库管理器，目标目录固定为四个

日期：2026-08-28 · 状态：已接受（在 ADR-0006、ADR-0010 中修订）

## 背景

Agent Skills 管理领域已有成熟工具：`npx skills`（vercel-labs，29.8k★，symlink + update，覆盖 78 个 agent 目录）、`gh skill`（GitHub CLI 官方，provenance + pin）。它们的空白在于：没有以「个人本地 skills 仓库为中心」的漂亮 TUI、没有按目标目录开关 symlink 的交互、不支持 ZCode。

用户的核心诉求是**切换小工具**：丝滑、流畅、响应快、轻量。

## 决策

- Skillberth 只做**本地库管理器**：TUI 浏览 + 开关 symlink + 更新 + 收编。
- 不做中心化 registry 客户端与版本解析——这部分继续使用现成工具。后续 ADR-0006 新增了「已知 Git URL 的 Clone 导入」；ADR-0010 进一步纳入「静态只读索引源发现、预览与单 Skill 子路径导入」。
- 目标目录固定为四个：`~/.agents/skills`、`~/.claude/skills`、`~/.codex/skills` 与 `~/.gemini/config/skills`。Codex 遵循 `CODEX_HOME`，排除其 `.system` 目录。四个 Target 共用扫描、链接和监听逻辑。

## 后果

砍掉约一半复杂度（安装源、registry、manifest、多目标探测），TUI 可以专注于切换体验。范围收缩换来的简单性是这个工具能保持轻量的前提。
