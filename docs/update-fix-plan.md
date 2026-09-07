# TUI update 修复计划

状态：已实现（2026-09-06）。以下方案已落入 core、tui 及回归测试；保留本文作为实现与验收记录。

## 1. 更新语义与范围

Skills 页 `u` 继续执行“Hub pull → 按名称逐个更新所有有 Upstream 的 Skill”。Hub 页 `u` 只 pull Hub。单个 Skill 失败或跳过后继续处理其他 Skill，最后汇总结果。此次不增加单项更新、并行更新或任务队列。

修复四个问题：收编前修改被覆盖、缺少 fast-forward 检查、原 URL 回车清空元数据、后台任务重复启动。复用现有 Git 缓存、目录物化和替换机制，保持 `skillsend.toml` 字段不变。

## 2. 收编基线与旧记录

### 问题

`Adopt()` 当前记录来源仓库的 HEAD 为 `Synced`，却把含本地修改的工作目录签名记为 `Tree`。随后 `HasLocalChanges()` 只比较当前目录与 `Tree`，把这些修改误认为已同步内容。

仅修正新收编记录不够：旧版已经写入的记录也存在同样风险，且现有字段无法分辨它们是否正确。

### 接口

```go
// 保留对外接口。
func Adopt(srcPath, hub string, m *Manifest) (SkillMeta, error)
func UpdateUpstreamSkill(hub, rel string, meta SkillMeta) (SkillMeta, error)

// 调用方提供已 fetch 的缓存，避免同一流程重复 fetch。
func HasLocalChanges(hub, rel string, meta SkillMeta, cacheDir string) (bool, error)

// 复用已有函数；repoDir 既可为普通仓库，也可为 bare cache。
func signatureOfUpstreamTree(repoDir, sha, sub string) (string, error)
```

### 实现

`core/adopt.go`：使用 `upstreamProvenance()` 已返回的源仓库路径，在移动目录、剥离 `.git` **之前**，物化 `meta.Synced` 下的 `meta.Path` 并取得签名，写入 `meta.Tree`。工作目录内容保持原样，不把本地修改写成基线。

来源有 Git HEAD 但对应提交不含该 Skill，例如尚未提交的新目录：保留来源信息，`Tree` 留空，收编仍可完成；后续 update 按现有 `ErrNoBaseline` 跳过。可先用 Git 查询区分“提交中不存在目录”和真正的读取失败；后者在移动前报错。无 Git 来源继续按自有 Skill 收编。

`core/git.go`：有 `Synced` 的记录，以缓存中该提交的目录内容为权威基线。`HasLocalChanges()` 比较当前目录与该快照，不能仅因当前签名等于旧 `meta.Tree` 就认定可覆盖。提交或目录无法读取时返回错误，不回退到可能错误的旧基线。

这会增加一次旧快照的物化；它用于保护已存在的错误记录，结果直接决定是否允许替换。复用现有签名函数，不新增哈希格式、版本字段或迁移程序。

`CheckStaleness()` 在已有 `EnsureBareClone()` 之后把缓存传入上述函数，使“本地修改”提示与实际更新判定一致。`Synced` 或 `Tree` 缺失的状态仍按未知基线处理；`e` 添加来源后的首次匹配由下述分支负责。

### `UpdateUpstreamSkill()` 顺序

1. `Tree` 为空：返回 `ErrNoBaseline`。
2. 获取一次上游缓存并解析目标 head。
3. `Synced` 为空：比较当前目录与目标 head 的内容。一致时同时设置 `Synced = head`、`Tree = 上游签名`；不同返回 `ErrDiverged`。此分支只建立基线，不替换目录。
4. `Synced` 非空：按该提交的真实内容判断本地差异；不同返回 `ErrDiverged`。
5. 目标 head 等于 `Synced`：返回已校正 `Tree` 的元数据，不替换目录。
6. 检查 fast-forward 关系，成功后才物化目标树并执行现有目录替换。
7. 返回新的 `Synced` 和 `Tree`，由调用方保存。

`updateAll()` 必须以 `newMeta != meta` 判断是否保存记录，不能只比较 `Synced`。展示时仍可用 SHA 是否变化区分“updated”与“up to date”。这样旧记录只有 Tree 被校正时也能保存。

## 3. 补足 fast-forward 检查

### 接口

```go
var ErrNonFastForward = errors.New("upstream history is not a fast-forward")

// 私有辅助函数，返回可用 errors.Is 判断的拒绝原因。
func requireFastForward(repoDir, synced, head string) error
```

在 `core/git.go` 中运行：

```text
git merge-base --is-ancestor <synced> <head>
```

退出码 0 允许更新，1 返回 `ErrNonFastForward`，其他错误保留 Git 诊断。当前 `runGit()` 会在存在 stderr 时丢失可供判断的进程退出码，因此此函数直接使用 `exec.Command` 和 `*exec.ExitError`，不通过匹配错误文本判断，也不重构整个 Git 执行层。

检查位于创建替换目录之前。上游回退、重写历史或切到不兼容分支均跳过；找不到旧提交则报具体错误。保留旧目录及元数据。

`updateAll()` 添加 `errors.Is(err, core.ErrNonFastForward)` 分支，报告 `skipped (upstream is not fast-forward)` 并继续后续 Skill。Hub 的 `PullFF()` 已使用 `git pull --ff-only`，无需更改接口。

## 4. 原 URL 保存应为无操作

保持 `updateUpstreamInput(msg tea.KeyMsg) (tea.Model, tea.Cmd)` 接口，不额外抽象上游配置服务。

提交时读取 manifest 中该 Skill 的现有记录，并按以下规则处理：

| 输入 | 行为 |
| --- | --- |
| 去除首尾空白后与已有非空 Source 相同 | 关闭输入框，提示未变更；不 Save、不计算签名，保留所有字段 |
| 非空且确实变化 | 延续现有行为，清空旧 Path、Ref、Synced，记录当前 Tree，等待首次匹配 |
| 空且存在记录 | 删除该记录并保存 |
| 空且不存在记录 | 无操作 |

真正换 URL 后，若计算当前签名失败，应直接返回错误，不保存半成品记录。此次不增加集合仓库路径编辑功能。

## 5. TUI 后台操作互斥

### 接口与状态

保留 `Model.busy`、`Model.refreshPending` 和 `Model.Update(tea.Msg)`，不引入锁、goroutine 池或任务 ID。互斥范围是同一个 TUI 实例触发的操作。

采用简单交互：后台任务执行期间暂停其他按键操作，保留退出能力；任务结束恢复输入。窗口尺寸与后台消息仍正常处理。此次不实现取消 Git 子进程。

### 消息处理

- 在 `Update()` 的 `tea.KeyMsg` 分支、进入各 modal 和页面处理器之前统一检查 `busy`。
- `ctrl+c` 保持退出；`q` 仅在没有文本输入、确认框等 modal 时作为退出键，避免把输入中的字母误当退出。
- 其他按键在 busy 时不创建命令，也不排队，包括重复 `u`、刷新 `r`、检查 `f`、提交、收编、Clone、编辑上游、打开编辑器和链接开关。
- modal 已打开时可能发生 watcher 刷新，因此拦截必须在 modal 分发之前；刷新结束后原 modal 继续使用。
- `openEditor()` 启动 `tea.ExecProcess` 前也设置 busy，其返回的 `opResultMsg` 完成后释放。
- `hubChangedMsg` 在 busy 时继续只设 `refreshPending`。任务完成后最多启动一次待处理扫描，在扫描结束前保持 busy。

检查 `opResultMsg` 的收尾：批量操作可能部分失败但仍带有效新 `state`，此时应接收状态并同时显示错误，不因 `err != nil` 丢弃扫描结果。否则用户无法可靠确认哪些 Skill 已更新。此改动放在同一消息处理函数中完成。

## 6. 回归测试与验收

测试使用临时本地 Git 仓库和缓存，不访问真实 Hub 或远端服务。已有四个临时复现用例作为正式测试的起点。

| 位置 | 具体失败场景 | 修复后断言 |
| --- | --- | --- |
| `core/scan_test.go` 收编测试 | 收编前修改已跟踪文件或增加未跟踪文件，上游随后更新 | 文件保留；update 返回 ErrDiverged |
| `core/git_test.go` | 手工构造旧版错误 Tree，当前文件与该 Tree 相同 | 仍能根据 Synced 识别本地修改并拒绝覆盖 |
| `core/git_test.go` | 本地修改已提交进 Hub 后更新 | 仍拒绝覆盖；不依赖 Hub 工作区是否 clean |
| `core/git_test.go` | 缺少旧提交、缺少上游目录 | 返回错误，原内容和元数据不变 |
| `core/git_test.go` | 正常前进、同一 SHA、上游回退、重写历史 | 前进成功，同 SHA 不替换，后两种明确拒绝 |
| `core/git_test.go` | 首次匹配或只校正 Tree | 返回的 Synced/Tree 一致；调用方保存 Tree 变化 |
| `tui/tui_test.go` | 集合仓库 Skill 按 e 后直接回车 | Path/Ref/Synced/Tree 及 manifest 文件内容不变 |
| `tui/tui_test.go` | 真正修改或清空 URL | 分别重新建立待匹配记录、删除记录 |
| `tui/tui_test.go` | 首个 u 的命令尚未完成，再按 u/r/f/c/g/e/space 等 | 无第二个操作命令；退出键仍可用 |
| `tui/tui_test.go` | modal 打开时 watcher 启动刷新，再按确认 | 不启动第二个任务；扫描完成后可以提交 |
| `tui/tui_test.go` | 更新期间多次文件事件、完成消息、后续扫描 | 只安排一次待处理扫描，busy 生命周期正确 |
| `tui/tui_test.go` | 一个 Skill 拒绝更新，另一个正常更新 | 后者成功且元数据保存，汇总及界面状态正确 |

每组先运行对应测试：若失败，修正其负责的判断或消息分发。全部改动完成后运行一次 `go test ./...` 和 `go build ./...`，分别发现共享接口导致的回归及主程序集成错误。若默认 Go 缓存不可写，使用临时目录作为 GOCACHE。

## 7. 实施顺序与文档

1. 落入四个已复现的回归测试，保留当前失败结果作为依据。
2. 修正收编基线、旧记录比较及 Tree 保存逻辑。
3. 补足 fast-forward 检查和错误汇总。
4. 修正 URL 未变化分支。
5. 统一 busy 拦截、编辑器生命周期和结果接收，补全 TUI 测试。
6. 更新 README 对后台按键行为的说明，完成整体验证。

ADR-0004 的总体决策无需改变，但“比较本地记录签名即可判断差异”的实现说明需要修订：对于已有 Synced 的记录，更新判断将核对其上游快照。此处是对原机制的明确调整，用于修复已存在的错误基线；实施时同步该 ADR 及 `SkillMeta.Tree` 注释。

当前工作区已有 README、Go 依赖及 TUI/watch 相关修改。实施时在此基础上做局部改动，保留用户已有工作，不重置或覆盖这些变更。
