# ADR-0007: Tauri 桌面壳复用 Go 引擎

日期：2026-12-17 · 状态：已接受

## 背景

TUI 的键盘工作流很快，但需要桌面应用和更适合浏览、审阅、批量操作的图形界面。`core` 已经承载扫描、symlink、收编、git 与 Upstream 更新的全部语义；用户点名要 Tauri 作为界面底层。

## 决策

- 提供 `desktop/` 下的 Tauri 2 应用。它把现有 Go 二进制作为 sidecar 启动：`skillsend ui --addr 127.0.0.1:0 --no-open`，从 stdout 读取随机回环端口，再让主窗口加载该地址。
- 浏览器界面、JSON API 与静态资源都仍由 Go 进程提供并 `go:embed` 进同一个二进制；Tauri 只负责原生窗口、生命周期与应用分发。Rust 不复制扫描、链接或 git 业务逻辑。
- `skillsend` 默认入口仍是 TUI。`skillsend ui` 保留为可独立在浏览器打开的界面，也是桌面版的开发与排障入口。
- 首次运行设置（选择 Hub）在界面内完成。面板启动时若没有有效配置，就由 `/api/setup` 保存 Hub 后直接进入 Skills；桌面端不要求用户先打开终端。

## 考虑过的其他方案

- **用 Rust 重写 core**：会复制链接安全、收编回滚、fast-forward 与内容签名等语义，并使 TUI 与桌面端出现两套实现；拒绝。
- **Electron / 含浏览器的独立应用**：分发体积和运行时成本更高，且不能满足用户对 Tauri 的选择。
- **Tauri 前端通过 invoke 调 Rust，再由 Rust 代理 Go**：增加一层 IPC 与错误映射；窗口直接加载 Go 的回环地址更简单，且前端可以在浏览器与桌面端保持一致。

## 后果

- 桌面安装包必须为每个目标平台带上 `skillsend` sidecar（按 target triple 命名）；`desktop/scripts/build-sidecar.mjs` 负责交叉编译并放入 `src-tauri/binaries/`。
- 界面只在 `127.0.0.1` 监听，并校验 Host、自定义请求头和 JSON Content-Type；不是可配置为局域网访问的服务。
- 构建桌面应用需要 Rust/Tauri 工具链，但不需要前端打包器：界面是没有构建步骤的原生 ES modules。
- sidecar 启动失败、Go 引擎提前退出或没有配置 Hub 时，窗口要有可见的反馈，不能停在隐藏或空白状态。
- 桌面启动 sidecar 时带 `--exit-on-stdin-close`：父进程退出会让 stdin 管道关闭，Go 进程据此自行关闭回环服务；正常关闭窗口时 Rust 还会显式 kill sidecar。这样即使窗口进程被信号终止，也不会留下孤立的本地服务。
