# ZFM 开发协作指南（AGENTS.md）

## 1. 项目定位与技术栈
- **目标**：纯原生渲染的轻量级现代桌面文件管理器（零 WebView、无 CGO）。
- **框架**：Go + [MyGo](https://mygo.run)（`github.com/egoist/mygo v0.11.0`，纯原生 GPU 渲染 `package ui`：macOS Metal / Windows D3D11）。
- **平台优先级**：macOS 优先，Windows 与 Linux 同步保障可编译、可打包、可用；Linux 运行依赖 GTK 3（glibc），打包配置见 `mygo.json` 的 `linux` 段，适配计划见 [docs/linux-port-plan.md](docs/linux-port-plan.md)。
- **详细迭代计划**：见 [docs/phase1-plan.md](docs/phase1-plan.md)。

## 2. 常用命令
```bash
go tool mygo dev                          # 热重载开发启动（推荐，自动构建 .app 并保留窗口位置）
go tool mygo vet .                        # Go vet + MyGo 原生 UI 生命周期静态检查
go test -count=1 ./...                    # 运行单测与无头 UI 测试（ui.NewTester）
GOOS=windows GOARCH=amd64 go build ./cmd/zfm  # Windows 交叉编译校验
GOOS=linux GOARCH=amd64 go build ./cmd/zfm    # Linux 交叉编译校验（CI 两平台都会跑）
go tool mygo build -platform linux/amd64     # 打包 deb / rpm / PKGBUILD / tar.gz
cd website && pnpm dev                    # 官网本地开发（Node ≥22.23.4、pnpm 9.12.2）
cd website && pnpm build                  # 官网构建，产物在 website/dist（部署到 CF Pages）
```

## 3. 目录架构与职责边界
- `cmd/zfm/`：程序入口、原生窗口配置（`TitleBarHidden`）、偏好加载/异步落盘与系统主题同步。
- `internal/config/`：配置与数据目录解析（`ResolvePaths`）及轻量用户设置持久化（主题、语言、视图模式、隐藏文件、文件夹置顶、排序、侧边栏宽度，原子写入 `settings.json`）；个人收藏作为有序实体列表独立写入 `bookmarks.json`（带 `version`，损坏时备份为 `.bad`）。
- `internal/core/`：纯业务状态与编排（`AppState` / `Tab` / `PaneState` / 异步操作队列），**禁止引入 UI 渲染依赖**。
- `internal/fsops/`：分批可取消目录扫描、低分配排序过滤、文件增删改查与流式复制/移动。
- `internal/platform/`：按 `darwin`/`windows`/`linux` build tag 隔离平台能力（回收站、卷/盘符、目录监听、隐藏文件、默认打开）。新增平台文件时注意收窄 `_other.go` 的 tag，避免同包函数重复定义。
- `internal/theme/`：暗色/亮色语义色板单例（零帧分配）。
- `internal/i18n/`：中英文双语枚举数组词典（O(1) 查表，零帧分配）。
- `internal/ui/`：MyGo 声明式渲染层（按 `app` / `sidebar` / `tabbar` / `toolbar` / `workspace` / `filelist` / `filegrid` / `context_menu` / `settings_modal` / `confirm_modal` / `widgets` 拆分）。
- `assets/icons/`：`go:embed` 内嵌精简 SVG 图标（**统一使用 [Tabler Icons](https://tabler.io/icons)** 官方矢量图标，全局 `sync.Once` 一次解析复用）。
- `website/`：Astro + Tailwind CSS v4 的 ZFM 官网（纯静态，部署在 Cloudflare Pages `zfm.xphub.dev`），开发与部署细节见 [website/README.md](website/README.md)。

### 官网（website/）约定
- **截图必须真实**：由 `ZFM_WEBSITE_SHOTS=1 go test ./internal/ui -run TestWebsiteShots` 调用 MyGo 无头渲染生成，禁止手工拼图或使用其它版本的界面；每个场景输出暗色 / 亮色两套，改完 UI 后重新生成并提交 `website/src/assets/shots/` 与 `website/public/og.png`。
- **演示数据不暴露本机信息**：截图演示目录固定在 `/Users/Shared/设计素材`，由测试独占创建并自动清理，不得改用个人目录。
- **下载链接按契约拼接**：`website/src/lib/release.ts` 从 `mygo.json` 读取版本号并按发布产物命名拼出 GitHub Releases 地址；修改产物文件名时必须同步改 `release.ts`，不要在页面里硬编码链接。
- **官网双语同步**：中文为默认路径，英文在 `/en/`；界面文案写在 `website/src/i18n/zh.ts` 与 `en.ts`（同一份 `Copy` 类型），不要在组件里写死文案；更新日志由根目录 `CHANGELOG.md` 提供，英文页直接展示中文条目。
- **隐私政策必须与应用行为一致**：匿名统计字段、开关位置、OCR 本地处理、官网访问统计（`tj.rss.ink`）等描述变更时，同步修改 `website/src/i18n/zh.ts` 与 `en.ts` 的 `privacyPage`。
- **统计脚本仅生产构建**：`website/src/layouts/BaseLayout.astro` 里的访问统计只在 `import.meta.env.PROD` 下加载；改动统计服务时要同步中英文隐私政策。
- **更新日志单一来源**：根目录 `CHANGELOG.md` 是唯一来源，官网构建时解析它并只展示不高于 `mygo.json` 版本的最近 10 个版本；英文页面直接展示中文条目，发版时不要再改站点文件。
- **主题**：颜色统一走 `website/src/styles/global.css` 的语义 token，靠 `<html data-theme="dark|light">` 切换，禁止在组件里散写 `dark:` 分支；默认跟随系统，手动选择存 `localStorage`，隐私政策需与存储行为保持一致。
- **保持轻量**：官网不引入客户端框架与网络字体，除访问统计外不引入其他第三方脚本；图标继续取自 Tabler Icons，站点数据不要放在 `src/data/`（根 `.gitignore` 的 `data/` 会忽略它）。

### 配置、数据与缓存路径约定
- 统一由 `internal/config.ResolvePaths()` 按环境分层解析（`ConfigDir` / `DataDir` / `CacheDir`），防止开发版与正式版配置冲突：
  - **环境变量覆盖**：设置 `ZFM_DATA_DIR` 时，全部落盘到 `<ZFM_DATA_DIR>/{config,data,cache}`。
  - **开发模式**（`go tool mygo dev` 自动注入 `MYGO_DEV=1`）：隔离到 `<项目根目录>/data/{config,data,cache}`（已加入 `.gitignore`）。
  - **生产环境**：遵循系统标准目录——macOS 配置与持久数据位于 `~/Library/Application Support/zfm`（`settings.json`、`bookmarks.json`），可重建缓存位于 `~/Library/Caches/zfm`；Windows 配置位于 `%AppData%\zfm`，持久数据与缓存分别位于 `%LocalAppData%\zfm` 与 `%LocalAppData%\zfm\cache`。

### 双栏分屏约定
- 每个 `Tab` 持有 `Panes []*PaneState`（1–2 个）+ `ActivePane`，顶栏「左右分栏」按钮或 `Cmd/Ctrl+\` 开关；开启时右栏以当前目录为起点，关闭时保留另一栏并立即释放被关闭面板的快照与指针。**不做上下/嵌套分屏**。
- 两栏各有独立的历史、选中与滚动状态；点击非激活栏的条目或空白处先切换焦点，快捷键只作用于激活栏。
- 跨栏拖动遵循与访达一致的规则：同卷默认移动、按住 Option（Windows Ctrl）复制；跨卷默认复制、按住 Cmd（Windows Shift）移动。

## 4. 已定稿的 UI 与交互规范
- **风格**：方案 A（原生极简）——通栏左侧边栏（顶部仅保留交通灯安全区与拖拽区，不显示多余应用名文字）+ 顶部一体化多 Tab 栏 + 导航/面包屑/过滤/视图切换/新建工具栏 + 主内容区 + 底部状态栏。
- **底栏对齐**：左侧底部栏（废纸篓 + 设置齿轮图标）与右侧状态栏统一固定 `36px` 高度，保证 1px 顶部分割线水平对齐。
- **全局偏好收口**：暗色/亮色/跟随系统、中文/English 统一放入**设置弹窗**（由废纸篓右侧齿轮按钮或 `Cmd/Ctrl+,` 打开），不堆砌在窗口右上角。
- **视图模式**：一期同时支持**详细列表视图**与**网格视图**。
- **侧边栏宽度**：左侧边栏右侧分割线可拖动调整宽度，范围固定 `216–320` DIP（最小宽度等于默认值 216，只允许向右拖宽）；双击分割线复位 216，聚焦分割线后可用 `←`/`→` 微调；宽度持久化到 `settings.json` 的 `sidebar_width`，折叠再展开保持不变（MyGo `ui.Split` 内建拖拽与钳制）。
- **删除策略**：默认**移入系统回收站**；右键菜单额外提供**永久删除…**并弹出二次确认框。
- **右键新建**：详细列表行满宽铺满视口时没有空白像素可右键，因此**条目右键菜单末尾同样提供「新建文件夹 / 新建文件」**（与空白区背景菜单判定一致，虚拟回收站内不提供）；网格视图共用同一菜单。
- **左右分栏**：顶栏按钮或 `Cmd/Ctrl+\` 开关双栏，右栏镜像当前目录；两栏均有独立历史与选中状态，跨栏拖动按同卷移动 / 跨卷复制处理。
- **压缩包预览**：选中单个压缩包按空格键打开只读预览弹窗（双击仍交给系统默认程序）；支持 zip / tar / tar.gz / tar.bz2 / tar.xz / 单个 .gz，`.7z`、`.rar` 与加密压缩包不支持解压；流式包超预览上限（`tar.gz` 256 MB、`tar.xz` 64 MB）时只给提示，仍可整包解压；废纸篓内禁止解压。解压产物输出到当前目录或同名文件夹，可只提取勾选条目。
- **图标规范**：应用内界面控件与回退用的文件类型矢量图标**统一使用 [Tabler Icons](https://tabler.io/icons)（MIT 协议）**，后续新增或替换图标均须从 Tabler Icons 官方 SVG 按需提取，**禁止手画或混用其他图标库**。合入 `assets/icons/` 时保持 `viewBox="0 0 24 24"`、移除 Tabler 占位空路径（`M0 0h24v24H0z`），描边图标统一 `stroke-width="1.8"`（`folder.svg` 例外，使用 Tabler `filled/folder.svg` 实心样式）。**文件条目图标优先取系统原生图标**（文档类型图标按扩展名缓存，`.app`/`.exe`/`.msi` 按路径缓存），文件夹、图片缩略图缺失与无扩展名条目仍用 Tabler 回退。
- **隐藏规则**：默认隐藏对齐系统语义——macOS 识别 `UF_HIDDEN` 标志（`/usr`、`/etc`、`~/Library` 等，与访达一致），Windows 识别 Hidden + System 属性（与资源管理器「隐藏受保护的操作系统文件」一致）。工具栏「隐藏文件」开关可临时显示；手动输入/补全路径不受隐藏过滤限制，系统目录仍可直接进入。
- **侧边栏分组**：快速访问（系统探测的已知文件夹，用户不可增删）→ 个人收藏（用户自选，空组隐藏、可折叠，折叠状态存 `settings.json`）→ 位置与设备。
- **个人收藏**：文件夹右键 / 目录空白区右键 / `Cmd(Ctrl)+D` 添加；上限 20 条，按路径去重，已在快速访问中的路径不重复添加；颜色默认灰色、共 7 色，圆点固定在名称右侧（仅存于 `bookmarks.json`，**不写入 Finder 标签扩展属性**）；右键可重命名、设色、拖拽排序与移除；失效目录只置灰不自动删除。收藏行**不接受文件拖放**（只接受收藏项排序负载），避免把文件误移动到收藏目录。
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
* 未经允许不得修改此文件，如果要重大调整需要修改，必须先提出
* 无明确要求和许可，不得去重新生成网站（website）截图
