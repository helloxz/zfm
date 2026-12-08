# ZFM 开发协作指南（AGENTS.md）

## 1. 项目定位与技术栈
- **目标**：纯原生渲染的轻量级现代桌面文件管理器（零 WebView、无 CGO）。
- **框架**：Go + [MyGo](https://mygo.run)（`github.com/egoist/mygo v0.11.0`，纯原生 GPU 渲染 `package ui`：macOS Metal / Windows D3D11）。
- **平台优先级**：一期优先 macOS，同时保障 Windows 可编译可用；Linux 延后。
- **详细迭代计划**：见 [docs/phase1-plan.md](docs/phase1-plan.md)。

## 2. 常用命令
```bash
go tool mygo dev                          # 热重载开发启动（推荐，自动构建 .app 并保留窗口位置）
go tool mygo vet .                        # Go vet + MyGo 原生 UI 生命周期静态检查
go test -count=1 ./...                    # 运行单测与无头 UI 测试（ui.NewTester）
GOOS=windows GOARCH=amd64 go build ./cmd/zfm  # Windows 交叉编译校验
```

## 3. 目录架构与职责边界
- `cmd/zfm/`：程序入口、原生窗口配置（`TitleBarHidden`）、偏好加载/异步落盘与系统主题同步。
- `internal/config/`：配置与数据目录解析（`ResolvePaths`）及轻量用户设置持久化（主题、语言、视图模式、隐藏文件、文件夹置顶、排序，原子写入 `settings.json`）。
- `internal/core/`：纯业务状态与编排（`AppState` / `Tab` / `PaneState` / 异步操作队列），**禁止引入 UI 渲染依赖**。
- `internal/fsops/`：分批可取消目录扫描、低分配排序过滤、文件增删改查与流式复制/移动。
- `internal/platform/`：按 `darwin`/`windows` build tag 隔离平台能力（回收站、卷/盘符、隐藏文件、默认打开）。
- `internal/theme/`：暗色/亮色语义色板单例（零帧分配）。
- `internal/i18n/`：中英文双语枚举数组词典（O(1) 查表，零帧分配）。
- `internal/telemetry/`：匿名使用统计上报（单 goroutine、异步非阻塞；仅打包发行版启用，开发版与未打包运行直接跳过）。
- `internal/ui/`：MyGo 声明式渲染层（按 `app` / `sidebar` / `tabbar` / `toolbar` / `workspace` / `filelist` / `filegrid` / `context_menu` / `settings_modal` / `confirm_modal` / `widgets` 拆分）。
- `assets/icons/`：`go:embed` 内嵌精简 SVG 图标（**统一使用 [Tabler Icons](https://tabler.io/icons)** 官方矢量图标，全局 `sync.Once` 一次解析复用）。

### 配置、数据与缓存路径约定
- 统一由 `internal/config.ResolvePaths()` 按环境分层解析（`ConfigDir` / `DataDir` / `CacheDir`），防止开发版与正式版配置冲突：
  - **环境变量覆盖**：设置 `ZFM_DATA_DIR` 时，全部落盘到 `<ZFM_DATA_DIR>/{config,data,cache}`。
  - **开发模式**（`go tool mygo dev` 自动注入 `MYGO_DEV=1`）：隔离到 `<项目根目录>/data/{config,data,cache}`（已加入 `.gitignore`）。
  - **生产环境**：遵循系统标准目录——macOS 配置与持久数据位于 `~/Library/Application Support/zfm`，可重建缓存位于 `~/Library/Caches/zfm`；Windows 配置位于 `%AppData%\zfm`，持久数据与缓存分别位于 `%LocalAppData%\zfm` 与 `%LocalAppData%\zfm\cache`。

### 二期双栏预留约定
- 一期**不做分屏**；每个 `Tab` 持有一个 `Panes []*PaneState` 切片（一期长度为 1），二期扩展为最多 2 个即可无缝支持**左右双栏分屏**（不做上下/嵌套分屏）。

## 4. 已定稿的 UI 与交互规范
- **风格**：方案 A（原生极简）——通栏左侧边栏（顶部仅保留交通灯安全区与拖拽区，不显示多余应用名文字）+ 顶部一体化多 Tab 栏 + 导航/面包屑/过滤/视图切换/新建工具栏 + 主内容区 + 底部状态栏。
- **底栏对齐**：左侧底部栏（废纸篓 + 设置齿轮图标）与右侧状态栏统一固定 `36px` 高度，保证 1px 顶部分割线水平对齐。
- **全局偏好收口**：暗色/亮色/跟随系统、中文/English 统一放入**设置弹窗**（由废纸篓右侧齿轮按钮或 `Cmd/Ctrl+,` 打开），不堆砌在窗口右上角。
- **视图模式**：一期同时支持**详细列表视图**与**网格视图**。
- **删除策略**：默认**移入系统回收站**；右键菜单额外提供**永久删除…**并弹出二次确认框。
- **右键新建**：详细列表行满宽铺满视口时没有空白像素可右键，因此**条目右键菜单末尾同样提供「新建文件夹 / 新建文件」**（与空白区背景菜单判定一致，虚拟回收站内不提供）；网格视图共用同一菜单。
- **图标规范**：应用内所有界面与文件类型矢量图标**统一使用 [Tabler Icons](https://tabler.io/icons)（MIT 协议）**，后续新增或替换图标均须从 Tabler Icons 官方 SVG 按需提取，**禁止手画或混用其他图标库**。合入 `assets/icons/` 时保持 `viewBox="0 0 24 24"`、移除 Tabler 占位空路径（`M0 0h24v24H0z`），描边图标统一 `stroke-width="1.8"`（`folder.svg` 例外，使用 Tabler `filled/folder.svg` 实心样式）。
- **隐藏规则**：默认隐藏对齐系统语义——macOS 识别 `UF_HIDDEN` 标志（`/usr`、`/etc`、`~/Library` 等，与访达一致），Windows 识别 Hidden + System 属性（与资源管理器「隐藏受保护的操作系统文件」一致）。工具栏「隐藏文件」开关可临时显示；手动输入/补全路径不受隐藏过滤限制，系统目录仍可直接进入。
- **根目录识别**：macOS 系统盘根目录下 Applications / Library / System / Users 在列表「类型」列与网格副标题显示用途文案（应用程序 / 资源库 / 系统 / 用户），**不改变真实名称、排序与搜索**，避免“显示中文名、输入英文路径”的割裂。

### 系统集成：接管访达打开（macOS）
- **目标**：其他应用的「打开文件夹」「在访达中显示」直接打开 ZFM，行为对齐 QSpace / ForkLift 的默认文件查看器。
- **两条通道缺一不可**（`mygo.json` 的 `macos.infoPlist` + `internal/platform/takeover_darwin.go`）：
  1. `CFBundleDocumentTypes` 声明 `public.folder` + `LSSetDefaultRoleHandlerForContentType`：覆盖 `open <dir>`、双击文件夹等「打开」路径，设置后立即生效；
  2. 全局偏好 `NSFileViewer`：覆盖多数应用 Reveal 所走的 `NSWorkspace` 文件查看器 API，需重启相关应用。
- **开关默认关闭**：设置弹窗 → 系统集成 →「接管访达打开」，首次开启需二次确认；状态以系统实际值为准（启动时用 `LSCopyDefaultRoleHandlerForContentType` 回读），不写入 `settings.json`。
- **不可接管**：Finder 桌面、打开/保存面板、AppleScript 直连 Finder、`open -R` 等硬编码路径；Windows 需改 `Winlogon\Shell`，明确不做。
- **注意**：`infoPlist` 会整键覆盖 MyGo 生成的 `CFBundleDocumentTypes`，后续若使用 `mygo.json` 的 `fileAssociations` 必须手动合并进该数组。
- **自查命令**：`ZFM_LS_PROBE=1 go test ./internal/platform -run TestLaunchServicesReadFolders -v` 打印当前 `public.folder` 默认处理器（只读，不改系统）。

### 隐私：匿名使用统计
- **默认开启、可随时关闭**：设置弹窗 → 隐私 →「匿名使用统计」。只上报 `product_id` / `app_version` / `os` / `os_version` / `arch` / `install_id` / `client_ts`，用于评估安装量、日活设备数与版本分布，不发送任何文件、路径或账号信息。
- **仅打包发行版启用**：开发版（`MYGO_DEV=1`）与未打包运行（版本号为空）不创建上报器，避免热重载污染数据。
- **触发规则**（满足其一，单 goroutine 每小时只做一次时间戳判断）：距上次成功上报 ≥ 12 小时；或上海自然日已变化（跨天补报，保证日活按上海日聚合时不缺失）。
- **配额保护**：失败仅对网络错误/5xx 重试一次（5s 后）；400/413 不重试；429 按 `X-RateLimit-Reset` 记入 `blocked_until`，当天不再尝试（服务端限制为每 IP 每天 10 次、跨产品共享）。
- **本地状态**：`<DataDir>/analytics.json`（`install_id` + `last_report_at` + `blocked_until`，0600、原子写入），**不写入 `settings.json`**；关闭统计不清除 `install_id`。
- **系统版本**：macOS 取 `kern.osproductversion` 并截断为 `major.minor`（如 `15.7`）；Windows 由 `RtlGetVersion` 的 build 号查营销版本表（如 `11 23H2`），未知 build 回退 `11`/`10`。

## 5. 性能、内存与代码红线
1. **零阻塞 UI 线程**：所有目录读取与文件 I/O 必须在后台 goroutine 异步执行，切目录通过 `context.Context` 取消过期任务。
2. **渲染帧零重计算**：`View(c *ui.Context)` 每帧只消费已准备好的快照与静态单例（色板、图标、文案），禁止在渲染帧内读盘、排序、ParseSVG 或频繁分配临时大对象。
3. **可视区虚拟化**：详细列表与网格视图均须按视口虚拟化渲染，大目录不得全量构建节点。
4. **及时释放内存**：关闭 Tab 立即置空切片尾部指针并释放其文件条目快照，控制历史栈上限。
5. **可维护性**：核心架构边界、并发取消与平台适配处必须写清晰中文注释；公共组件与工具函数合理抽离复用。
6. **变更必检**：每次改完 UI 或核心逻辑，至少执行 `go tool mygo vet .` 与 `go test ./...`。


## 开发辅助

* 涉及 mygo 框架调用，如果不清楚的时候可以先去：https://mygo.run/llms.txt 进行查询，避免盲目猜测。

## 约束

* 在开发和提出功能需求的，你需要评估是否符合轻量级文件管理器的定位，如果需求不合理或者功能过重，需要单独说明指出。
