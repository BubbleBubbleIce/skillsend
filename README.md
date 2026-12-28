# Skillberth

<img src="desktop/src-tauri/icons/128x128@2x.png" alt="Skillberth app icon" width="92" align="right" />

一个本地 Agent Skills 管理面板：以一个 git 仓库（**hub**）为唯一真源，通过 per-skill symlink 把技能「借给」`~/.agents/skills`、`~/.claude/skills`、`~/.codex/skills` 与 `~/.gemini/config/skills`。

CLI/TUI 是一个 Go + Bubble Tea 单二进制，冷启动几十毫秒。另有一个 Tauri 2 桌面应用：它复用同一个 Go 引擎和内嵌的本地界面，提供更适合浏览、审阅和批量操作的 UI。浏览、开关、搜索、更新、反向审计与仓库同步在两种界面里都能完成。

> 产品显示名是 **Skillberth**（*A berth for every skill*）。命令行 `skillsend`、Go module、GitHub 仓库名、`~/.config/skillsend/` 与 `skillsend.toml` 暂时保留旧 slug，以兼容旧安装与已有链接；原因与范围见 [ADR-0008](docs/adr/0008-skillberth-brand.md)。

## 它不做的事

**不接管 skill registry。** 远程市场搜索、版本解析和 `npx skills` / `gh skill` 的安装流程仍交给对应工具。Skillberth 支持整仓导入、在公开 HTTPS 仓库中选取 Skill，以及在 Discover 中搜索本地索引。

目标目录固定为 Agents、Claude、Codex、Antigravity 四个，不做配置化扩展（ADR-0001）。

## 安装

**macOS 桌面版**适用于 Apple Silicon 和 macOS 12 及以上版本。[下载 Skillberth v0.6.0 安装镜像](https://github.com/BubbleBubbleIce/skillsend/releases/download/v0.6.0/Skillberth_0.6.0_aarch64.dmg)，打开后将 Skillberth 拖入 Applications。桌面版使用临时签名，未经 Apple 公证，首次打开时可能受到系统拦截。

### 命令行与终端版

在 macOS 或 Linux 上使用 Go 1.26.4 及以上版本安装终端版。

```bash
go install github.com/BubbleBubbleIce/skillsend@latest
```

也可以从源码构建。

```bash
git clone https://github.com/BubbleBubbleIce/skillsend.git
cd skillsend
go build -o skillsend .
./skillsend
```

不论哪种方式，运行时都依赖 **`git` 在 PATH 中** —— hub 的 pull / push / 提交以及 upstream 更新都是调 git 完成的。除此之外无其他依赖，二进制是静态链接的。

## 快速开始

首次运行会问一次 hub 路径，写入 `~/.config/skillsend/config.toml`：

```toml
hub = "/Users/you/my_dev/skills"
```

之后每次启动直接进面板。换机器时 `git clone` 到任意路径，改这一行即可。

桌面应用第一次启动会显示设置页，直接在界面里选择 Hub 目录，不需要先在终端里跑一次 TUI。

## 模型

```
hub（git repo，唯一真源）          target 目录（只放链接）
├── grilling/SKILL.md     ──▶    ~/.agents/skills/grilling → hub/grilling
├── tdd/SKILL.md                 ~/.claude/skills/grilling  → hub/grilling
├── pdf/SKILL.md
└── skillsend.toml                ⚠ deveco-cli/  ← 外部条目：只显示，不改动
```

- **Hub**：唯一存放 skill 实体的 git 仓库，路径可自定义。
- **Skill**：一个含 `SKILL.md` 的文件夹（[Agent Skills 格式](https://agentskills.io)）。
- **Target**：链接目的地目录，固定四个。目录不存在时不会自动创建。
- **Link（直链）**：`target/<skill> → hub/<skill>` 的单跳 symlink。**启用 = 链接存在，禁用 = 链接不存在。**「已启用」按链接解析（任意跳数）是否最终落在 hub 内判定，因此既有的链式链接也能被正确识别。
- **外部条目**：target 中不指向 hub skill 的链接或实体目录。工具只显示，永不改动。
- **收编（adopt）**：把外部实体 skill 目录移入 hub 并在原位建直链的**显式**操作。
- **Upstream**：第三方 skill 的来源 git URL，记录于 `skillsend.toml`，更新时逐个 fast-forward pull。

## 桌面应用（Tauri）

`desktop/` 是 Tauri 2 桌面壳。它在启动时把同一份 Go 二进制作为 sidecar 跑起来（`skillsend ui --addr 127.0.0.1:0 --no-open`），读出本次随机的回环端口，然后让原生窗口加载该地址。Tauri 负责窗口和生命周期，扫描、链接、Git 与 Upstream 语义全部仍由 Go `core` 执行，没有第二套实现。

![Skillberth 的 Skills 界面](docs/images/skills.png)

早期版本截图包括[首次设置](docs/images/setup.png)和[深色主题](docs/images/skills-dark.png)。图标设计见[纸船、卡片与折带](docs/images/icon-directions.png)和[早期方案](docs/images/icon-studies.png)。

从源码运行（需要 Go 1.26+、Rust、Node.js 与当前平台的 WebView 依赖）：

```bash
cd desktop
npm install
npm run dev
```

打包：

```bash
npm run build
```

`scripts/build-sidecar.mjs` 会根据 Rust 的 target triple 把 Go sidecar 编到 `src-tauri/binaries/skillsend-<triple>`，Tauri 会把它带进安装包。默认产物位于 `desktop/src-tauri/target/release/bundle/`。macOS Developer ID 签名和公证尚未配置。

桌面界面与浏览器界面共用同一套静态资源（`webui/assets/`），目前包括：

- **Skills**：搜索与筛选、按 Target 开关直链、阅读 SKILL.md、编辑 Upstream、预览差异、单项更新、删除 Skill、检查/更新全部、从 Git 导入。
- **Targets**：反向审计每一条目，收编外部实体目录，移除外部链接/断链；真实目录与外部内容仍需显式确认。
- **Hub**：未提交文件列表、逐文件 diff、带提交范围确认的 commit 弹窗、pull/push、Upstream 追踪与更新报告。
- **Discover** 管理索引源、查找和预览 Skill，也能按 Git 仓库浏览和多选导入。
- **Codex 插件**：顶部工具栏按需读取 `$CODEX_HOME`（默认 `~/.codex`）中的用户配置和插件缓存。可查看附带的 Skills 并切换整个插件，保存后重启 Codex。仅修改已有的 `[plugins."名称@来源"]` 下的 `enabled` 布尔值。仅有远程安装标记的插件只读，缓存有多个版本时不猜测当前 Skills。插件不参与 Hub 收编、更新或链接。
- **备份管理**：从任一页面的顶部工具栏查看、恢复或删除当前 Hub 的备份。

不开桌面壳也可以直接用浏览器版：

```bash
skillsend ui                    # 自动打开浏览器
skillsend ui --no-open          # 只打印地址
skillsend ui --addr 127.0.0.1:49856
```

它只监听回环地址并校验 Host、自定义请求头与 `Content-Type`，不会暴露到局域网。`skillsend` 默认入口仍是 TUI；`skillsend ui` 与桌面版适合作为图形界面的开发/排障入口。首次启动若没有有效 Hub 配置，界面内会显示设置页。

### 阅读 Skill（v0.6.0）

在 **Skills** 列表点击名称或旁边的书本图标，直接阅读 `SKILL.md`。点「查看原文」可查看包含文件头的完整 Markdown，点「复制原文」可复制全文。在正文和原文之间切换时，两个视图各自保留滚动位置。按 Esc 关闭并返回列表。

点击行内的描述可打开管理详情，顶部也有「阅读 SKILL.md」入口。需要查看同目录的其他文件时，选择「浏览文件」。

### 个人整理与场景切换（v0.5.0）

- 在 **Skills** 列表点击星标收藏。选择 Skill，打开「分组与标签」，输入一个分组和多个以逗号分隔的标签。组合使用收藏、分组、标签、链接状态和搜索，或选择「未分组」查找待整理的 Skill。来源组的开关仍作用于整个来源。
- 点击 **场景**，从当前开关创建或新建空白场景。按 Skill 和 Target 选择「启用」「停用」「保持」。保存不会改变链接。「预览并切换」列出路径与冲突，确认后才执行。删除场景不会移除现有链接。
- 场景只操作标准直链。执行前若发现配置或待操作链接有变化，需要重新预览。跨目录执行中遇到错误时会报告已完成的数量。个人设置按本机 Hub 路径存放在 `~/.config/skillsend/libraries/`，不参与 Hub 的 Git 同步。

详见[场景设计和验收条件](docs/profiles-plan.md)。

### 从仓库挑选 Skill（v0.4.0）

1. 打开 **Discover → 浏览 Git 仓库**，输入公开 HTTPS Git 仓库地址，可指定分支、标签或提交。也可以从 **Skills → 从 Git 导入** 选择「浏览并选择」，或在已有 HTTPS Upstream 的详情中选择「浏览同仓 Skill」。
2. 扫描会在 Hub 外缓存裸仓，识别根目录和深层子目录的 `SKILL.md`，包括 `skills/.curated/<名称>`。搜索名称或路径，勾选需要的条目。已有和冲突项可以预览，无法重复导入。
3. 逐项审阅，再确认导入。每批重新核对上游提交，已变化时需重新扫描。各项单独写入 `Hub/<名称>`，保留 Upstream，失败或取消不会撤销已完成项。单独使用「整仓 Clone 导入」仍只识别根目录或一级子目录。
4. 确认导入后可为成功项选择 Target。默认不选，点击「确认启用」才建立直链。遇到链接冲突时保留 Skill 和已成功的链接，可以处理后重试。

**浏览文件** 可在 Skills 详情或远程预览中打开。通过目录树查看 Markdown 或源文本、复制原文。超过 1 MiB、二进制及非 UTF-8 文件仅展示信息。预览不运行脚本、不加载文档中的外部资源，远程文件从本地缓存按已审阅的提交读取。

**macOS 桌面版** 首次设置可选择 Hub 文件夹。侧栏底部可以在 Finder 中打开 Hub 或查看版本。Skills 详情提供复制路径、在 Finder 中显示和使用默认应用打开 `SKILL.md`。浏览器版保留手动输入路径和复制功能。

### 通过索引查找和导入

在桌面或浏览器中按 `4` 打开 **Discover**，再按 `/` 搜索。内置清单随应用更新，关键词、索引源、标签和状态筛选都在本地完成。

1. 选择条目后，应用会联网读取 Git 仓库。首次预览会在 Hub 外缓存整个裸仓。核对来源、分支、目录、提交、`SKILL.md` 原文和文件列表。脚本标记只作提示，请自行审阅来源与内容。
2. 点击「导入到 Hub」。即使仓库里有多个 Skill，应用也只会把选中的子目录放到 `Hub/<名称>` 并记录 Upstream。上游提交或索引条目变化后需重新预览。已有同名内容会阻止导入。
3. 选择要启用的 Target 或稍后再设置，也可以去 Hub 检查变更。导入不会执行 Skill 脚本、自动创建 Target 链接或自动提交。

![Skillberth Discover 界面](docs/images/discover.png)

在 **Discover → 管理索引源** 中，可添加、编辑、启停、移除订阅，或单独测试与刷新。测试连接会联网校验格式，保存配置只改动 Hub 根目录的 `feeds.toml`。移除或停用索引源会保留已导入的 Skill。文件被其他工具修改时请重新读取。对于无法无损编辑的 TOML 格式，请手动修改。

也可以手动订阅可信的静态 JSON 清单。把示例 URL 换成自己的地址，点击「重新扫描」后在 Discover 里选择「刷新索引」。刷新失败仍可浏览上一次成功的缓存。配置文件随 Hub 同步，请勿放入令牌或其他凭据。

```toml
[[feeds]]
name = "team"
url = "https://example.com/skills-catalog.json"
enabled = true
```

参见[索引格式与导入规则](docs/discover-plan.md)和[内置清单](core/catalog.json)。如需关闭内置精选，在首个 `[[feeds]]` 之前设置 `builtin = false`。

## TUI

三个视图（`1` / `2` / `3` 或 `tab` 切换）。

窗口达到 100 列时，Skills / Targets 显示列表与详情双栏；不足 100 列时自动切成单栏，`enter` 查看当前条目的详情，`esc` 返回列表。调整窗口大小会即时重新布局。窗口小于 30 列或 8 行时提示扩大窗口。

搜索、Upstream 编辑、提交与 Clone 输入框固定在底部，不会被长列表挤掉；确认提示也会预留空间。自动重扫尽量保留选中的 Skill / Target 条目，条目消失时选中附近条目。

详情页可以阅读完整的 `SKILL.md`，长行自动换行；Hub 页保留全部改动文件和过时检查结果。详情、Hub、diff、提交范围、帮助和更新结果都支持 `PgUp` / `PgDn` 翻页、`home` / `end` 跳到首尾。普通阅读视图显示当前行范围；diff、帮助和更新结果还支持 `j/k` / `↑/↓` 逐行滚动，Hub 文件列表中这些键用于选择文件。diff、帮助与更新结果用 `esc` 关闭。

Skills 页的 `u` 更新会显示当前 Skill 和已完成数量，结束后汇总 updated / current / skipped / failed 数量。按 `v` 可查看本次运行的逐项结果、跳过原因及完整错误；结果保留在本次会话中，重扫不会清空，下次更新完成后替换。

Ref 支持分支、标签和提交 SHA，留空使用默认分支。Path 填写仓库内相对目录，留空使用仓库根目录。任一字段变更后重新核对同步基线。单项更新不会拉取 Hub。浏览器和桌面端的 Hub 页可清理已失踪 Skill 的 Upstream 记录。

**删除 Skill 前会自动备份。** 确认后，应用先在 `~/.config/skillsend/backups/` 下创建独立的时间戳目录。备份失败会停止删除。成功后移除 Hub 实体、对应的 Target 链接和 Upstream 记录，并清理空合集目录。

在桌面端或浏览器顶部打开**备份管理**。列表仅显示当前 Hub 的删除备份，按时间倒序排列。展开「查看详情」可查看原路径、备份目录、Target 链接、文件名及总大小。

- **一键恢复**会还原 Skill 目录及原有的 Upstream 记录，按原链接名重建直链。恢复保留备份，不会自动提交。原路径、同名 Skill、Upstream 记录或链接位置已被占用时，先处理冲突再重试。
- **删除**需再次确认，仅永久移除选中的备份，不影响已恢复的 Skill。

如需手动找回，将备份中 `hub/` 下的 Skill 按原相对路径复制回 Hub。若有 `skillsend.toml`，只合并该 Skill 的记录。参照 `deletion.json` 中的链接清单重新启用。备份包含未跟踪和被 Git 忽略的文件，需自行保管和清理。

**强制同步不创建删除备份**，可能永久丢失本地改动。

上游预览忽略 `.DS_Store` 和 `.git`。浏览器和桌面端点击文件名展开行级差异。TUI 中用 `j/k` 选择文件，按 `d` 查看差异，按 `Esc` 返回预览。差异从本地缓存读取，不重复拉取上游，单文件最多展示 256 KiB。Hub 的提交预览仍展示实际 Git 变更。

批量更新会显示已完成数量和当前 Skill。浏览器和桌面端点击「取消」，TUI 在上游检查、预览或更新期间按 `Esc`，均可中止操作。已完成的更新与同步记录会保留。

一轮更新或过时检查中，同一上游 URL 只拉取一次，合集里的多个 Skill 共享拉取结果；首次建立缓存只执行 clone。同源拉取失败也只尝试一次，每个受影响的 Skill 都会显示错误，其他上游继续处理。下次操作会重新拉取，不会沿用上次结果。

**Skills** — hub 全部 skill 列表 + 详情栏（SKILL.md 预览、upstream、各 target 链接状态、脏状态）。

Skills 按来源分组，优先使用 Hub 记录的 Upstream，其次按 Skill 名称匹配 Agents 安装记录。推断出的来源只用于分组，不会自动写入 Upstream。桌面端选定组内的 Target 后可「启用整组」或「停用整组」。TUI 用 `h/l` 选择 Target，按 `E` 启用或 `X` 停用。筛选只改变显示，操作包含该来源的所有 Skill。未标注来源的 Skill 仍逐项操作。整组启用前检查名称冲突，执行中遇错会停止并保留已完成的链接变更。

Antigravity 的独立全局目录为 [`~/.gemini/config/skills`](https://antigravity.google/docs/skills/)，也会读取 Agents。关闭专属链接后，Agents 提供的同名 Skill 仍可能可用。

**Targets** — 按来源分组，列出各 Target 中的条目及其类型。Codex 默认使用 `~/.codex/skills`，设置 `CODEX_HOME` 时使用该目录下的 `skills`。其内置 `.system` 不参与管理。Codex 也会读取 Agents，通常无需在两处启用同一个 Skill。

Agents 从 `~/.agents/.skill-lock.json` 识别 GitHub 来源。Hub 直链优先按已记录的 Upstream 分组。桌面端在来源旁点击「批量收编」，TUI 按 `A` 收编同来源的筛选结果。确认前可查看名单，链接和同名冲突不参与。收编逐项将目录移至 `Hub/<名称>` 并原位建直链，移除嵌套 `.git`。优先记录 Git 来源，否则沿用安装记录中的仓库、子路径和有效提交号。预检失败不移动，执行中遇错停止，保留已完成项。

| 标记 | 含义 |
| --- | --- |
| `●` | hub 直链（已启用） |
| `○` | 未启用 |
| `◌` / `▣` | 外部链接 / 外部实体目录 |
| `✕` | 断链 |
| `⚠` | 名称与 hub skill 冲突，或存在未提交改动 |

Skills / Targets 支持大小写不敏感的多关键词搜索，词之间为 AND，可分别命中不同字段。名称和显示名支持按 Unicode 字符顺序缩写（`cdr` 命中 `code-review`、`图检` 命中 `图谱检索`）；描述、路径只做连续包含。Skills 还可搜索来源 URL；Targets 可搜索 `.agents` / `.claude` / `.codex` / `Antigravity`、来源、解析路径，以及 Hub 链接对应 Skill 的名称、显示名和描述。搜索直接使用已有扫描数据，输入不触发 Git、网络或全文读取。

Skills 状态按 `All → Enabled → Disabled → Modified` 循环；Enabled / Disabled 针对 `h/l` 当前焦点 Target。Modified 只表示该 Skill 在 Hub 中的未提交文件变化，不代表与上游存在差异，也不包含单独修改 `skillsend.toml`；Hub Git 状态不可用时会明确提示。Targets 状态按 `All → Hub links → External links → External dirs → Broken → Name conflicts` 循环，Name conflicts 仅指扫描标记的同名外部实体目录冲突。

两页分别保留当前会话的查询和状态，搜索与状态组合生效，底部显示匹配数 / 全部条目数。再次 `/` 可继续编辑原查询；输入中的 `esc` 恢复编辑前的查询，列表中的 `esc` 只清关键词，`ctrl+l` 清除全部筛选。窄屏详情中的 `esc` 优先返回列表，`/` 和 `s/S` 会先返回列表，`ctrl+l` 只在列表生效。操作反馈优先显示，下一次搜索、筛选或导航会恢复筛选摘要；自动重扫保留条件和仍然可见的选中项。

**Hub** — 未提交文件列表，以及 hub 仓库的 pull / push / commit / 过时检查。

文件列表保留 Git 的暂存区 / 工作区状态，新增目录展开为单个文件。`j/k` 或 `↑/↓` 选择文件，`enter` 打开完整 diff，新增行为绿色、删除行为红色；新增、修改、删除和重命名都可预览，二进制文件显示 Git 的差异提示。diff 展示打开时相对 HEAD 的最终工作区内容，与全量暂存提交的语义一致；预览不会改动暂存区，`esc` 返回原来的文件选择和滚动位置。

按 `c` 后，正文展示本次**全部**提交文件及新增 / 修改 / 删除状态，底部输入提交说明；可先用翻页键查看完整范围，再按 `enter` 全量暂存并提交，`esc` 取消。仅暂存全部后仍有差异的文件会列入范围；已暂存修改又恢复到 HEAD 的文件不会列入。若输入说明期间文件范围发生变化，提交会先返回更新后的范围，保留说明，重新查看后再按 `enter`。重命名在提交范围中按旧路径删除、新路径新增展示。

### 键位

| 键 | 作用 | 视图 |
| --- | --- | --- |
| `1` `2` `3` / `tab` | 切换视图 | 全局 |
| `j` `k` / `↑` `↓` | 移动光标 / 选择文件 | Skills / Targets / Hub |
| `enter` / `esc` | 查看详情 / 返回列表 | 窄屏 Skills / Targets |
| `PgUp` / `PgDn` | 滚动翻页 | 详情 / Hub / diff / 提交范围 / 帮助 / 更新结果 |
| `home` / `end` | 跳到首尾 | 详情 / Hub / diff / 提交范围 / 帮助 / 更新结果 |
| `v` | 查看最近一次更新结果（`esc` 关闭） | 全局 |
| `r` | 重新扫描 | 全局 |
| `t` | 切换 Catppuccin 配色 | 全局 |
| `?` | 帮助 | 全局 |
| `q` / `ctrl+c` | 退出 | 全局 |
| `space` | 启用 / 禁用当前 target 的链接 | Skills |
| `h` `l` | 切换焦点 target | Skills |
| `/` | 搜索并保留原查询（enter 确认，esc 取消本次编辑） | Skills / Targets |
| `s` / `S` | 正向 / 反向切换状态筛选 | Skills / Targets |
| `esc` | 列表中清空关键词，保留状态 | Skills / Targets |
| `ctrl+l` | 列表中清空关键词和状态 | Skills / Targets |
| `o` | 用 `$VISUAL` / `$EDITOR` 打开（macOS 无则 Finder 打开） | Skills |
| `e` | 编辑 Source、Ref、Path，`Tab` 切换字段，`Enter` 保存，清空 Source 删除记录 | Skills |
| `U` | 预览当前 Skill 的文件差异与最近 20 条上游提交，`Enter` 更新，受阻时 `F` 再按 `y` 强制同步 | Skills |
| `D` | 预览删除范围，干净时按 `y`，有本地改动时输入 Skill 目录名并回车，`Esc` 取消 | Skills |
| `u` | 更新全部：hub pull + 所有 upstream fast-forward | Skills |
| `space` | 禁用该 hub 直链 | Targets |
| `a` | 收编外部实体目录（逐个确认） | Targets |
| `A` | 确认收编当前 Target 中同来源、符合筛选且无名称冲突的外部 Skill | Targets |
| `x` | 删除外部链接 / 断链（逐个确认，**只删链接**） | Targets |
| `u` / `p` | hub pull / push | Hub |
| `enter` / `esc` | 打开选中文件的 diff / 返回文件列表 | Hub |
| `c` | 展示全部提交文件，输入 message 后 enter 全量暂存并提交 | Hub |
| `f` | 过时检查：按上游仓库 fetch，显示落后提交数与本地改动 | Hub |
| `g` | 输入 GitHub/Git URL，clone 并导入 skill | Hub |

所有网络操作异步执行，失败内联提示，不会阻塞或崩溃面板；离线时浏览、切换、收编照常可用。面板会监听 Hub 与 Target 目录，在文件、目录或链接发生变化后自动重扫；仍可用 `r` 手动重扫。后台操作进行时会忽略其他操作键，保留 `q` / `ctrl+c` 退出，完成后恢复操作。

更新前后的差异会保持未提交状态，由你审阅后再 `c` 提交 —— 更新只负责把上游内容搬到位。

## 配色

Catppuccin。默认按终端背景自动选择（暗底 Mocha，亮底 Latte），可用环境变量固定，也可在面板里按 `t` 循环：

```bash
SKILLSEND_FLAVOR=macchiato skillsend   # latte | frappe | macchiato | mocha
```

背景保持透明，不覆盖你自己的终端底色。

## 数据落在哪

| 文件 | 位置 |
| --- | --- |
| 配置 | `~/.config/skillsend/config.toml` |
| upstream 元数据 | `<hub>/skillsend.toml` |
| 上游 bare clone 缓存 | `<用户缓存目录>/skillsend/upstreams`（macOS：`~/Library/Caches/skillsend/upstreams`） |

`skillsend.toml` 每条记录含 `source` / `ref` / `path` / `synced` / `tree`：`synced` 是上游 commit sha（用于统计 behind），`tree` 记录目录内容签名（忽略 `.git` 与 `.DS_Store`）。更新时用上游缓存中 `synced` 对应的快照核对本地内容。未建立基线时，只有本地内容与目标快照一致才能直接采纳。

## 安全边界

1. Skill 实体只存在于 hub，绝不复制进 target。
2. 真实目录仅通过显式收编、Clone 导入、子路径导入、更新、删除或恢复 Skill 改动。Targets 页删除操作只移除链接。
3. 绝不主动迁移、重写或「修复」既有链接（包括既有的链式链接），一切变更由你显式触发。
4. 普通更新和批量更新只做 fast-forward。单项强制同步需预览并二次确认，会覆盖整个 Skill 目录。
5. 上游内容更新采用「物化到暂存目录 → 原子交换」，失败即回滚，绝不先删后建。
6. Git clone 先落到 hub 内的暂存目录；只导入根目录或直接子目录含 `SKILL.md` 的仓库，导入时剥离内层 `.git` 并记录 upstream。

### 同名冲突

hub 是唯一真源、target 只放链接，所以同名冲突的定义是：target 里有一个**解析不进 hub** 的同名外部条目，与 hub skill 撞名。工具绝不覆盖任何非 hub 链接（一律 `ErrConflict` 并内联报错），冲突只标记、不代你裁决。分两种情况：

- **外部链接占名**（Targets 视图 `◌`）：此情况不打 ⚠（冲突标记只打在外部实体目录上），在 Skills 视图按 `space` 启用时才会报 `ErrConflict`。处理：Targets 视图选中该条目按 `x` 删除链接（逐个确认，只删链接、不动它指向的内容），再回 Skills 视图 `space` 启用 hub 版本。
- **外部实体目录占名**（Targets 视图 `▣` + `⚠ conflict`）：`space` / `x` / `a` 全部拒绝——收编也会因 hub 已有同名 skill 而失败（`ErrConflict`），必须显式裁决：
  - 留 hub 版本：手动删除或移走外部目录（如 `rm -rf ~/.agents/skills/<name>`，或先 `mv` 到别处备份），再回面板 `space` 启用；
  - 留外部版本：把 hub 里的同名 skill 改名或删掉，再回 Targets 视图 `a` 收编——外部目录移入 hub、原位建直链，若它本在 git 仓库中，upstream 来源也会记入 `skillsend.toml`。

## 开发

```bash
go build ./...
go test ./...
```

```
main.go       启动、首次运行引导、targets 常量
config.go     ~/.config/skillsend/config.toml 读写
core/         状态模型与全部变更操作（唯一测试接缝）
  scan.go     扫描 hub 与 target，产出 State
  links.go    Enable / Disable / RemoveLink
  adopt.go    收编外部实体目录
  git.go      pull / push / commit / 上游 fetch 与更新
  manifest.go skillsend.toml 读写
  tree.go     目录内容签名
tui/          Bubble Tea 界面（core 之上的薄壳）
ui.go         `skillsend ui` 回环 HTTP 服务与 sidecar 启动
webui/        JSON API、内嵌静态资源（普通 ES modules，无需前端构建）
desktop/      Tauri 2 桌面壳、sidecar 构建脚本与图标
```

`core` 与 UI 层解耦：所有状态变更都在 `core`，`tui`、`webui` 和 Tauri 窗口只负责渲染与交互。

### 发版

推送 `v*` 标签后，GitHub Actions 运行测试，GoReleaser 生成带更新记录的 Release 草稿，跳过终端包和校验文件的上传。公开发布时只附一个 Apple Silicon 版 DMG。

```bash
version=$(node -p "require('./desktop/package.json').version")
git tag "v$version"
git push origin "v$version"
```

等待草稿生成，在 Apple Silicon Mac 上按[打包说明](desktop/README.md#package)构建并验证同一版本的 DMG，然后上传。

```bash
gh release upload "v$version" "desktop/src-tauri/target/release/bundle/dmg/Skillberth_${version}_aarch64.dmg"
gh release view "v$version" --json assets --jq '.assets[].name'
```

在 GitHub 上检查草稿说明，确认附件列表中只有该 DMG 后点击 **Publish release**。

贡献前请读 [`CONTEXT.md`](CONTEXT.md)（术语与不变量）和 [`AGENTS.md`](AGENTS.md)（issue 追踪约定）。设计决策与取舍见 [`docs/adr/`](docs/adr/)。
