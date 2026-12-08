# ZFM Linux 适配实施计划

> **状态**：P0 与 P1-a~d 已实施并通过本机校验（编译、vet、单测、交叉编译、打包自检）；真机验收与官网下载页待完成，详见第十节实施记录
> **目标平台**：Linux x86_64 / arm64（glibc），与现有 macOS / Windows 并存
> **范围内**：P0 打包与发布；P1 四项能力（目录监听 / 打开方式 / 平台术语 / 卷枚举）
> **范围外**：接管 `inode/directory`、回收站跨卷聚合、根目录用途文案、OCR 等（见「不做的事」）

---

## 一、可行性结论（已验证）

| 验证项 | 结果 |
| --- | --- |
| `GOOS=linux GOARCH=amd64 go build ./...` | 通过 |
| `GOOS=linux GOARCH=arm64 go build ./...` | 通过 |
| `GOOS=linux go vet ./...`（含测试包编译） | 通过 |
| `go tool mygo build --platform linux/amd64` | 产出可执行文件、`.desktop`、图标、`.deb`、`.rpm`、`PKGBUILD`、`.tar.gz`、`install.sh` |
| `go tool mygo build --platform linux/arm64` | 同上，deb `arm64` / rpm `aarch64` |
| `darwin/arm64`、`windows/amd64`、`freebsd/amd64` 交叉编译 | 均通过（用于确认 build tag 收窄后不误伤其他平台） |

**运行时依赖**：GTK 3（MyGo 通过 dlopen 使用，无需开发头文件）、glibc（二进制经 purego 动态链接 `libdl.so.2` / `libc.so.6`，**不支持 musl/Alpine**）。构建机不需要 C 工具链。

**开箱即用的部分**（本次不改）：文件浏览/排序/搜索、复制移动删除、XDG 已知目录、缩略图（纯 Go 回退）、系统回收站（GIO `g_file_trash`，会写 `.trashinfo`）、文件与类型图标（GIO + GTK 图标主题）、文件剪贴板（GTK `text/uri-list`）、`xdg-open`、终端 / VS Code / Zed 打开、多 Tab / 分栏 / 编辑器 / Markdown 预览。

---

## 二、范围与不做的事

**本次做**

1. P0：`mygo.json` 的 Linux 打包配置、发布 CI、构建矩阵校验。
2. P1-a 目录监听：Linux inotify 单层监听，替代当前的空实现。
3. P1-b 打开方式：修复 `.desktop` 路径被当作可执行文件启动的错误。
4. P1-c 平台术语：Linux 下「回收站 / 文件管理器」等词条，避免出现「访达」「废纸篓」。
5. P1-d 卷枚举：`/proc/self/mounts` 枚举 + 标签 + 可弹出判定；弹出作为可选能力（探测不到就隐藏按钮）。

**不做的事（记录原因，避免反复讨论）**

| 事项 | 原因 |
| --- | --- |
| 注册 `inode/directory`（等同「接管访达打开」） | MyGo `fileAssociations` 强制要求 `ext`，且会影响 macOS/Windows 注册表/Info.plist；需单独立项 |
| 回收站聚合各卷 `.Trash-$UID` | 需要解析 `.trashinfo` 的 `Path=`，收益低于成本；本期只映射 `~/.local/share/Trash/files` |
| 根目录用途文案（`/usr`、`/etc` 等） | 纯展示打磨，留到 P2 |
| Linux 上的「其他…」应用选择器 | 无过滤的 GTK 文件框，选中二进制也无法带文件参数启动；本期直接隐藏 |
| 网络盘轮询兜底 | 每秒全目录 stat，大目录成本高；退回现有「窗口聚焦刷新」即可 |
| OCR / 完全磁盘访问 / 系统「打开方式」弹窗 | 已有平台门控，Linux 自动隐藏，无需改动 |

---

## 三、对 macOS / Windows 的影响评估

**结论**：技术风险低；两个平台**不新增 goroutine、fd、监听句柄与堆对象**，仅增加几百字节静态字符串。

| 事项 | Windows | macOS | 共享文件中的实际改动 |
| --- | --- | --- | --- |
| 目录监听 | 无（`dirwatch_windows.go` 不动） | 无（`dirwatch_darwin.go` 不动） | `dirwatch_other.go` 的 tag 加 `&& !linux`（不参与 win/mac 编译） |
| 打开方式 | 无（走系统弹窗分支，不进该代码） | 低（「其他…」在 mac 恒显示） | `context_menu.go` 一行平台判断 |
| 平台术语 | 低（词表逐字冻结） | 低（词表逐字冻结） | `i18n.go` 一次三态分支 + 测试 |
| 卷枚举 | 无（实现隔离） | 无（实现隔离） | 仅把两个函数移出 `platform_other.go`（不参与 win/mac 编译） |

**三条纪律**（评审时逐条核对）：

1. **不改共享契约**：`Volumes()`、`rememberVolumeNames`、`VolumeKey`、`DirWatchEvent`、`normalizeWatchPaths` 一律不动；所有新逻辑只出现在 `_linux.go` 或无 tag 的纯函数中。
2. **共享层只允许「默认值不变」的机械改动**：i18n 的两条旧分支逐字保留；`context_menu.go` 的判断在 macOS/Windows 恒为 false。
3. **不碰 `VolumeKey`**：它用 `st_dev` 判断同卷（拖拽移动/复制语义），必须留在 `platform_other.go`；把它挪进 Linux 文件是唯一会「静默退化」的坑。

---

## 四、文件清单

### 新增（Go）

| 文件 | build tag | 职责 |
| --- | --- | --- |
| `internal/platform/dirwatch_linux.go` | `linux` | inotify 单层监听：`DirWatcher` / `NewDirWatcher` / `SetPaths` / `Close`（既有 `dirwatch_test.go` 放开 Linux 后覆盖真跑用例） |
| `internal/platform/openwith_open_linux.go` | `linux` | `.desktop` 启动：`gio launch`，回退纯 Go 解析 `Exec=` |
| `internal/platform/desktop_entry.go` | 无 | **纯函数**：解析 desktop entry 的 `Exec=` 与字段码展开（任何平台可单测） |
| `internal/platform/desktop_entry_test.go` | 无 | Exec 行解析、引号/转义、`%f/%F/%u/%U/%%` 展开用例 |
| `internal/platform/openwith_open_other.go` | `!darwin && !windows && !linux` | 原 `openWithAppPlatform`（`exec.Command`） |
| `internal/platform/volumes_other.go` | `!darwin && !windows && !linux` | 原实现：仅返回根卷 `/` |
| `internal/platform/volumes_linux.go` | `linux` | 读 `/proc/self/mounts`、label 反查、`Ejectable` 判定、弹出 |
| `internal/platform/volumes_linux_test.go` | `linux` | 弹出命令选择、label 回退 |
| `internal/platform/volumes_parse.go` | 无 | **纯函数**：mounts 文本 → `[]Volume`（无 syscall，任何平台可编译） |
| `internal/platform/volumes_parse_test.go` | 无 | 解析单测（转义、伪 fs 过滤、去重、排序），**macOS/Windows CI 也能跑** |

### 修改（Go）

| 文件 | 改动 |
| --- | --- |
| `internal/platform/dirwatch_other.go` | tag 改为 `!darwin && !windows && !linux` |
| `internal/platform/dirwatch_test.go` | Skip 条件加入 `linux`，让既有用例在 Linux 真机跑 |
| `internal/platform/openwith_other.go` | 只保留系统弹窗、剪贴板、应用枚举；`openWithAppPlatform` 移出 |
| `internal/platform/platform_other.go` | 仅删除 `listVolumesPlatform` / `ejectVolumePlatform`，其余（含 `VolumeKey`）原样 |
| `internal/i18n/i18n.go` | `applyPlatformStrings(goos string)` 三态；新增 Linux 分支与 `RootVolume` 词条 |
| `internal/i18n/i18n_test.go` | 更新调用签名；补 Linux 断言与「三平台互不影响」用例 |
| `internal/core/state.go` | 根卷 `Name` 为空时回退到 `i18n.RootVolume`（仅 Linux 触发） |
| `internal/ui/context_menu.go` | `buildOpenWithMenu` 的「其他…」在 Linux 隐藏 |

### 修改（配置 / CI / 文档）

| 文件 | 改动 |
| --- | --- |
| `mygo.json` | 新增 `linux` 段（见 5.1） |
| `.github/workflows/release.yml` | 新增 Linux job；macOS/Windows job 增加 Linux 交叉编译校验 |
| `README.md` | 平台说明、快捷键表补 Linux |
| `docs/phase1-plan.md` | 更新「Linux 延后至后续阶段」与三期表述 |
| `AGENTS.md` | 第 1 条平台优先级、目录职责中的 build tag 说明补 `linux` |

### 官网（可与发版解耦，单独 PR）

`website/src/lib/release.ts`、`website/src/i18n/types.ts`、`website/src/i18n/zh.ts`、`website/src/i18n/en.ts`、`website/src/components/DownloadDialog.astro`、`website/src/components/HomePage.astro`。

---

## 五、实施步骤

### 5.1 P0：打包与发布（0.5 人天，无业务代码）

**改动**

1. `mygo.json` 增加：

```json
"linux": {
  "maintainer": "xiaoz <xiaoz93@outlook.com>",
  "comment": "轻量、原生、零 WebView 的桌面文件管理器",
  "categories": ["FileManager", "Utility"],
  "webview": false,
  "command": "zfm"
}
```

   - `webview:false`：去掉 deb/rpm/PKGBUILD/install.sh 里的 `libwebkit2gtk-4.1-0`（当前 deb 依赖实测包含它）。
   - `categories`：主分类在前，应用菜单归到「文件管理器」。
   - `command`：提供 `~/.local/bin/zfm` / `/usr/bin/zfm` 命令；不设置则只有应用菜单入口。

2. `.github/workflows/release.yml`：
   - 新增 `linux` job（`ubuntu-latest`，`go tool mygo build -platform linux/amd64`，只发 amd64），加入 `release` 的 `needs` 与上传清单（`*.deb`、`*.rpm`、`*.tar.gz`、`PKGBUILD`、`install.sh`、`update-*.json`）；
   - macOS / Windows job 各加一步 `GOOS=linux GOARCH=amd64 go build ./...`（约 10 秒，防止 Linux 专属 build tag 写错而这两个平台的 CI 看不见）。

**验收**

- `dpkg-deb -I` 的 `Depends` 只剩 `libgtk-3-0 | libgtk-3-0t64`（可另加后端探测到的运行库）。
- 解包后的 `.desktop` 含 `Categories=FileManager;Utility;`、`StartupWMClass=zfm`、`Exec=zfm`。
- 发布页出现 amd64 的 deb / rpm / tar.gz / PKGBUILD / install.sh；`SHA256SUMS` 覆盖齐全。

### 5.2 P1-a：目录监听（0.8 人天）

**现状**：`dirwatch_other.go` 是空实现，Linux 上外部改动不会自动刷新，只能靠窗口重新聚焦时的静默校验。

**实现要点（`dirwatch_linux.go`）**

- `unix.InotifyInit1(IN_CLOEXEC | IN_NONBLOCK)`；另开 `pipe2` 作为唤醒 fd，用 `unix.Poll` 同时等两者（对应 darwin 版的 `EVFILT_USER`）。
- 掩码：`IN_CREATE | IN_DELETE | IN_MOVED_FROM | IN_MOVED_TO | IN_MODIFY | IN_ATTRIB | IN_DELETE_SELF | IN_MOVE_SELF | IN_ONLYDIR`。
- 解析 `unix.InotifyEvent`，用 `wd → path` 表把事件归到目录；长度非零时跳过名字段。
- `IN_DELETE_SELF | IN_MOVE_SELF | IN_IGNORED` → `DirWatchEvent{Dir, Removed: true}`，并移除该 wd，使同名目录重建后能重新挂接。
- `IN_Q_OVERFLOW` → 对全部已监听目录各发一次普通事件（等价「整目录可能变了」）。
- 复用共享的 `normalizeWatchPaths`；`SetPaths` 集合未变时零系统调用直接返回；`Close` 可重入。
- 只监听 1~2 个可见目录，不递归，与 darwin/Windows 的资源模型一致。

**不做**：不接 `mygo.WatchFiles`。原因：要么让 `internal/platform` 直接依赖 mygo（破坏分层），要么在共享 `dirwatch.go` 加注入钩子并机械改名三处构造器（增加 macOS/Windows 的共享改动），且 MyGo 的 `WatchFiles` 依赖已初始化的宿主后端，纯单测跑不起来。

**测试**

- `dirwatch_test.go` 的跳过条件已放开 Linux，在 Linux 真机上会直接跑「建/删/改名/切换目录/目录被删」用例。
- 该用例只依赖标准库与临时目录，不引入额外测试文件。

**验收**

- 终端里 `touch` / `mv` / `rm` 当前目录 → 1 秒内列表更新（大目录按现有阈值放宽）。
- 当前目录被删除或移走 → 回到上级或弹出既有提示，不残留句柄。
- `ls /proc/<pid>/fd` 只多出被监听目录数（1~2）与唤醒管道。
- macOS/Windows 回归：`go test ./...` 全绿，自动刷新行为不变。

**降级**：inotify 初始化失败时返回错误，`StartDirWatch` 现有逻辑会记录日志并回退到聚焦刷新，不阻断启动。

### 5.3 P1-b：打开方式（0.3 人天）

**现状**：Linux 上 `mygo.Shell.InstalledApps` 返回的 `Path` 是 `/usr/share/applications/code.desktop`，而 `openWithAppPlatform` 直接 `exec.Command(desktopPath, file)`，点击必失败。

**改动**

1. `openwith_other.go` 拆分：`openWithAppPlatform` 移到 `openwith_open_other.go`（`!darwin && !windows && !linux`）。
2. 新增 `openwith_open_linux.go`：把「文件 + 应用 → 命令」抽成纯函数（便于单测）：
   - `appPath` 以 `.desktop` 结尾 → `gio launch <desktop> <file>`；
   - 其余（用户手选可执行文件）→ 直接 `exec.Command(appPath, file)`；
   - `gio` 不存在时回退：读取 desktop entry 的 `Exec=`，去掉 `%f/%F/%u/%U` 占位符后追加文件路径。
3. `internal/ui/context_menu.go`：`buildOpenWithMenu` 末尾的「其他…」在 Linux 下不渲染（`runtime.GOOS == "linux"`；该文件已有同风格判断）。macOS/Windows 条件恒 false，行为不变。

**不做**：不实现 Linux 的应用选择器；推荐应用列表（按 `matchInstalledApp` 匹配已装应用）保持不变，Linux 下 VS Code / Zed 等能正常命中。

**验收**

- Linux：右键 `.md` → 打开方式 → VS Code 真正打开该文件，无报错。
- Linux：菜单不再出现「其他…」。
- macOS：打开方式子菜单仍含「其他…」，选择后可用（回归）。
- Windows：仍是系统「打开方式」弹窗（回归）。

### 5.4 P1-c：平台术语（0.2 人天）

**改动**

- `applyPlatformStrings(goos string)`：`darwin` / `windows` 两条分支逐字保留，新增 `linux` 分支。
- Linux 词条：

| key | zh | en |
| --- | --- | --- |
| `Trash` | 回收站 | Trash |
| `MenuMoveToTrash` | 移入回收站 | Move to Trash |
| `ConfirmDeleteSingle/Multi` | 将被彻底删除，且无法从回收站恢复。 | will be permanently deleted and cannot be recovered from Trash. |
| `ToastMovedTrash` | 已将 %s 移入回收站 | Moved %s to Trash |
| `OpenInSystemTrash` | 在文件管理器中打开 | Open in File Manager |
| `OpenInFileManager` | 在文件管理器中打开 | Open in File Manager |
| `AppFileManager` | 文件管理器 | File Manager |
| `EmptyTrashDir` | 回收站为空 | Trash is empty |
| `Movies` | 视频 | Videos |

- 同步 `i18n_test.go`：更新调用签名，新增 Linux 断言，并补一条「连续切换三平台后互不污染」的用例。

**注意**：`internal/i18n/i18n.go` 与 `internal/ui/context_menu.go` 当前在工作区已有未提交改动（个人收藏相关），需先落地那部分再叠加，避免覆盖；建议整份计划在收藏功能合并后另开分支实施。

**验收**

- Linux 中文界面不出现「访达」「废纸篓」；英文界面不出现 Finder。
- macOS / Windows 词条与改动前逐字一致（测试断言）。

### 5.5 P1-d：卷枚举与弹出（0.8 人天）

**现状**：`listVolumesPlatform` 只返回 `/`，侧边栏「位置与设备」看不到 U 盘 / 移动硬盘。

**改动**

1. `platform_other.go` 删除 `listVolumesPlatform` / `ejectVolumePlatform`；新增 `volumes_other.go`（`!darwin && !windows && !linux`）保留原实现；`VolumeKey` 等其余函数**原地不动**。
2. 新增 `volumes_parse.go`（无 build tag，纯函数）：`parseProcMounts(data []byte) []Volume`
   - 解八进制转义 `\040` `\011` `\012` `\134`；
   - 跳过伪文件系统：`proc sysfs devpts tmpfs devtmpfs cgroup cgroup2 mqueue hugetlbfs securityfs debugfs tracefs bpf autofs configfs ramfs squashfs nsfs efivarfs fusectl fuse.gvfsd-fuse overlay`；
   - 按规范化挂载点去重；根卷 `/` 固定放在首位，其余按路径字典序；
   - 过滤失败/空路径，保证返回的每一项 `Path` 都是绝对路径。
3. `volumes_linux.go`：
   - 读 `/proc/self/mounts` → `parseProcMounts`；
   - 名称：`/dev/disk/by-label/*` 反查设备得到 label，失败回退挂载点 `filepath.Base`；
   - `Ejectable`：挂载点在 `/media/$USER|/run/media/$USER|/mnt` 下，且系统存在可用的卸载工具（`udisksctl` 或 `gio`）时才为 true；
   - `ejectVolumePlatform`：`udisksctl unmount -b <dev>`，回退 `gio mount -e <mountpoint>`；两者都不存在时按钮不显示，而不是点了报错。
4. 不改 `Volumes()`、`rememberVolumeNames`、`VolumeNameForPath`、`Volume` 结构体。

**测试**

- `volumes_parse_test.go`：固定 mounts 文本（含转义、伪 fs、bind mount 重复、无 label）→ 断言结果与顺序；该文件**无 tag**，macOS/Windows CI 也会跑。
- `volumes_linux_test.go`：根卷存在且绝对路径、无设备时弹出报错、`/proc/self/mounts` 可读时可找到根卷。

**验收**

- Linux：插入 U 盘 → 侧边栏「位置与设备」出现对应条目（窗口聚焦时刷新，≤1 秒）；拔出后消失；`/` 始终在首位。
- Linux：`udisksctl` 不可用时无「弹出」按钮，且无报错 toast。
- macOS/Windows：卷/盘符列表与刷新时机不变；Windows `$Recycle.Bin\<SID>` 枚举仍正常（`Volumes()` 契约未变）。
- 回归：`go test ./...` 全绿。

---

## 六、测试与构建矩阵

```bash
# 1) 静态与单测（macOS 本机）
go tool mygo vet .
go test -count=1 ./...

# 2) 交叉编译矩阵（任何一台机器都能跑）
for t in linux/amd64 linux/arm64 darwin/arm64 windows/amd64 freebsd/amd64; do
  GOOS=${t%/*} GOARCH=${t#*/} go build ./... || echo "FAIL $t"
done

# 3) 安装包自检
go tool mygo build -o /tmp/zfm-dist --platform linux/amd64,linux/arm64
dpkg-deb -I /tmp/zfm-dist/linux-amd64/zfm_*_amd64.deb
rpm -qip /tmp/zfm-dist/linux-amd64/zfm-*1.x86_64.rpm   # 有 rpm 时
```

**Linux CI 环境**：`sudo apt-get update && sudo apt-get install -y libgtk-3-0 libgtk-3-0t64 fonts-noto-cjk`（`ui.NewTester` 需要 Pango/fontconfig，但不需要显示器；若遇到初始化失败再加 `xvfb-run`）。

**当前 CI 的实际取舍**：`.github/workflows/release.yml` 的 Linux job 只做 `go tool mygo vet .` + 打包（以及 macOS/Windows job 上的 `GOOS=linux go build ./...` 交叉校验）。`go test ./...` 需要 GTK/Pango 运行库，首次接入有失败风险，建议在独立的 Linux CI 工作流里开启并稳定后再并回发布流水线。

**真机验收清单**

| # | 场景 | 通过标准 |
| --- | --- | --- |
| 1 | GNOME Wayland 启动 | 窗口正常、无双重标题栏、窗口按钮不与 Tab 栏重叠 |
| 2 | GNOME X11 启动 | 同上；边缘拖拽可缩放 |
| 3 | 中文输入（fcitx5 / ibus） | 重命名、编辑器、搜索框内可正常输入与选词 |
| 4 | HiDPI（200%） | 图标、文字、行高不发虚、不错位 |
| 5 | 外部改动 | 终端 `touch`/`mv`/`rm` 1 秒内刷新 |
| 6 | 目录被删 | 回到上级或给出提示，不崩溃 |
| 7 | U 盘 / SD 卡 | 插入出现、拔出消失、有标签 |
| 8 | 拖拽入/出 | 与文件管理器互相拖拽文件成功；跨卷语义正确（同卷移动、跨卷复制） |
| 9 | 打开方式 | VS Code / Zed 真正打开目标文件 |
| 10 | 复制粘贴文件 | 与 Nautilus/Dolphin 互粘贴成功 |
| 11 | 回收站 | 删除进回收站；在系统文件管理器里可「还原」 |
| 12 | 文案 | 中英文均无「访达」「废纸篓」「Finder」 |

---

## 七、发布与官网、文档同步

1. **版本**：建议随下一个 minor 版本（如 `v0.4.0`）发布 Linux 产物。
2. **release.yml**：Linux job 产物纳入 `release` 上传与 `SHA256SUMS.txt`。
3. **官网**（可与发版解耦）：
   - `release.ts` 的命名契约新增：`zfm_${version}_amd64.deb`、`zfm-${version}-1.x86_64.rpm`、`zfm-${version}-linux-amd64.tar.gz`；
   - `types.ts` 的 `DownloadOptionId` 增加 `linux-deb-amd64` / `linux-rpm-x64` / `linux-tar-amd64`；
   - `DownloadDialog.astro` 去掉 Linux 的「开发中」分支，展示 deb / rpm / tar.gz 三个下载项 + 依赖说明与 `install.sh` 一行安装命令；
   - `HomePage.astro` 的 Linux 按钮从禁用态改为可用；`zh.ts` / `en.ts` 删除「Linux 版开发中」「Linux build is in development」等文案，更新 FAQ 与首页平台说明。
4. **文档**：`README.md` 平台说明与快捷键表（Windows → Windows / Linux）；`docs/phase1-plan.md` 更新平台目标与三期表述；`AGENTS.md` 第 1 条与目录职责补 `linux`。

---

## 八、工作量与建议顺序

| 阶段 | 内容 | 估算 |
| --- | --- | --- |
| P0 | 打包配置 + CI + 产物自检 | 0.5 人天 |
| P1-a | 目录监听（inotify） | 0.8 人天 |
| P1-b | 打开方式 | 0.3 人天 |
| P1-c | 平台术语 | 0.2 人天 |
| P1-d | 卷枚举与弹出 | 0.8 人天 |
| 联调 | Linux 真机冒烟 + 回归 | 1~1.5 人天 |
| 收尾 | 官网 + README/docs | 0.5 人天 |
| **合计** | | **约 4~4.5 人天** |

**顺序**：P0 → P1-a → P1-b → P1-c → P1-d → 真机联调 → 官网/文档。前两项完成后即可出一个可安装、可日常使用的 Linux 包，后三项可在同一版本内补齐。

**回滚**：四项互相独立，均可单独回退。若某项在真机出现阻塞问题：

- 目录监听 → 退回空实现，保留聚焦刷新；
- 打开方式 → 隐藏「打开方式」子菜单，只留系统默认打开；
- 卷枚举 → 退回仅返回根卷 `/`（原 `volumes_other.go` 行为）；
- 平台术语 → 回退到 macOS 词条（仅文案问题）。

---

## 九、已确认决策

1. **根卷显示名**：显示为「根目录」（英文 `Root`）。实现方式：Linux 的根卷 `Volume.Name` 留空，由 `core.applyVolumes` 在「名字为空且路径为根」时使用新增的 i18n 键 `RootVolume`，这样中英文界面都正确，不写入硬编码中文。
2. **弹出降级**：接受「探测不到 `udisksctl` 就隐藏按钮」；不做事后报错提示。
3. **发布节奏**：由发布流程决定，本文档只保证产物命名与官网契约一致（见第七节），不锁定版本号或 tag 策略。
4. **架构范围**：Linux 首期只发布 amd64；arm64 的代码路径与交叉编译仍然保留（`GOOS=linux GOARCH=arm64 go build ./...` 通过），待有真机验证需求时再启用。

**剩余前置条件**

- 真机环境：需要一台 Linux（发行版、桌面环境、X11/Wayland 任一组合）用于第六节的真机验收；没有真机时只能完成交叉编译与单测验证。
- 工作区顺序：个人收藏相关改动当前未提交（`i18n.go`、`context_menu.go` 等），本计划在其之上实施，先落地收藏功能可减少合并冲突。

---

## 十、实施记录

### 已完成的改动

| 阶段 | 落地内容 |
| --- | --- |
| P0 | `mygo.json` 新增 `linux` 段（`webview:false`、`FileManager` 分类、`command:zfm`、维护者）；`release.yml` 新增 Linux job（仅 amd64），macOS/Windows job 各加一步 `GOOS=linux go build ./...` 交叉校验 |
| P1-a | `dirwatch_linux.go`（inotify + 唤醒管道 + `Poll`）；`dirwatch_other.go` tag 收窄；`dirwatch_test.go` 放开 Linux |
| P1-b | `openwith_other.go` 拆分；`openwith_open_linux.go`（`gio launch` + `Exec=` 回退）；`desktop_entry.go` 纯解析；UI 在 Linux 隐藏「其他…」 |
| P1-c | `applyPlatformStrings` 三态；Linux 词表；新增 `RootVolume` 键；`core.applyVolumes` 在根卷名称为空时回退本地化文案 |
| P1-d | `volumes_parse.go`（纯函数，无 tag）；`volumes_linux.go`（挂载表 + by-label + 弹出）；`volumes_other.go` 承接其余类 Unix |
| 文档 | `README.md`、`docs/phase1-plan.md`、`AGENTS.md`、本计划 |

### 本机校验结果（macOS 主机）

| 校验项 | 结果 |
| --- | --- |
| `go build ./...` | 通过 |
| `go test -count=1 ./...` | 全绿（含 platform / i18n / core / ui） |
| `go tool mygo vet .` | 通过 |
| `GOOS=linux GOARCH=amd64/arm64 go build ./...` | 通过 |
| `darwin/arm64`、`windows/amd64`、`freebsd/amd64` 交叉编译 | 通过（build tag 收窄未误伤其他平台） |
| `GOOS=linux go vet ./...` 与 Linux 测试包编译 | 通过 |
| `go tool mygo build -platform linux/amd64` | 产出 `.deb` / `.rpm` / `PKGBUILD` / `.tar.gz` / `install.sh`；deb `Depends` 仅剩 GTK；`.desktop` 含 `Comment`、`Categories=FileManager;Utility;`、`StartupWMClass=zfm`；`PKGBUILD` 为 `depends=('gtk3')`；`install.sh` 的 `command_names='zfm'` |

### 仍需完成

1. **Linux 真机验收**：第六节的 12 项检查（Wayland/X11、IME、HiDPI、插拔 U 盘、拖拽、打开方式等）必须在一台 Linux 机器上完成，本机无法替代。
2. ~~**官网下载页**~~：已完成（`release.ts` / `types.ts` / `DownloadDialog.astro` / `HomePage.astro` / `zh.ts` / `en.ts`）。注意链接按命名规则提前拼好，首次 Linux 发布前点击会 404。
3. **Linux 单测 CI**（可选）：在独立工作流中安装 GTK/Pango 运行库后跑 `go test ./...`，稳定后再并入发布流水线。
4. **Windows / macOS 回归冒烟**：目录自动刷新、卷/盘符列表、打开方式子菜单三项人工确认一次。
