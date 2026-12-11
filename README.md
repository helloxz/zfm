# ZFM

ZFM 是一款原生、简洁、零 WebView 的桌面文件管理器：基于 [MyGo](https://mygo.run) 框架编写，界面由原生 GPU 直接绘制，没有 Electron，也没有 WebView2，内置图片查看器/文本编辑/音频播放等功能。

支持 macOS 13+、Windows 10/11 与 Linux（x64 / arm64，运行需要 GTK 3）。

## 功能特点

- **零 WebView**：没有 Electron，也没有 WebView2，启动更快，使用更流畅。
- **多标签与左右分栏**：像浏览器一样管理目录，单栏 / 双栏一键切换，每个分栏保留独立的历史与选中状态。
- **个人收藏**：右键把常用文件夹加入侧边栏，可设置颜色圆点、别名与拖拽排序，也能随时移除。
- **详细列表与网格视图**：按需生成并缓存缩略图，大目录也能保持流畅。
- **内置图片查看器**：滚轮/方向键切换，查看尺寸与文件信息，可直接删除。
- **内置文本编辑器**：查找、换行控制、编码显示，支持 Markdown 即时预览。
- **内置 OCR（仅 macOS）**：调用系统 Vision 框架离线识别图片文字，图片不会离开电脑。
- **接管访达（macOS）**：可设为默认的文件夹打开方式，随时可关闭。
- **文件拖入拖出**：支持拖到其他应用、从其他应用拖入，复制粘贴也能跨应用。
- **系统回收站**：默认移入回收站，永久删除需要二次确认；支持查看文件属性。
- **原生外观**：暗色 / 亮色主题跟随系统，中英文界面，系统原生图标与隐藏文件语义。

## 部分截图

主界面：

![ZFM 详细列表](website/src/assets/shots/list-dark.png)

左右分栏操作：
![ZFM 左右分栏](website/src/assets/shots/split-dark.png)

内置 Markdown 预览：

![ZFM 文本编辑器与 Markdown 预览](website/src/assets/shots/editor-dark.png)

macOS 支持 OCR 识别：

![ZFM 图片查看器与 OCR](website/src/assets/shots/ocr-dark.png)

## 快捷键

macOS 使用 `⌘`，Windows / Linux 使用 `Ctrl`。

### 文件浏览

| 操作 | macOS | Windows / Linux |
| --- | --- | --- |
| 新建标签页 | `⌘ T` | `Ctrl T` |
| 关闭标签页 | `⌘ W` | `Ctrl W` |
| 编辑路径 | `⌘ L` | `Ctrl L` |
| 过滤当前目录 | `⌘ F` | `Ctrl F` |
| 刷新目录 | `⌘ R` | `Ctrl R` |
| 新建文件夹 | `⇧ ⌘ N` | `Ctrl ⇧ N` |
| 详细列表视图 | `⌘ 1` | `Ctrl 1` |
| 网格视图 | `⌘ 2` | `Ctrl 2` |
| 切换左右分栏 | `⌘ \` | `Ctrl \` |
| 切换分栏焦点 | `⇧ ⌘ \` | `Ctrl ⇧ \` |
| 打开选中项 | `Enter` / 双击 | `Enter` / 双击 |
| 快速预览（图片 / 文本 / Markdown） | `Space` | `Space` |
| 重命名 | `F2` | `F2` |
| 返回上级目录 | `⌘ ↑` | `Ctrl ↑` |
| 查看属性 | `⌘ I` | `Ctrl I` |
| 收藏 / 取消收藏当前文件夹 | `⌘ D` | `Ctrl D` |
| 编辑文本 | `⌘ E` / `F4` | `Ctrl E` / `F4` |
| 复制 / 剪切 / 粘贴 | `⌘ C` / `⌘ X` / `⌘ V` | `Ctrl C` / `Ctrl X` / `Ctrl V` |
| 复制路径 | `⌥ ⌘ C` | `Ctrl ⇧ C` |
| 移入回收站 | `⌘ ⌫` | `Delete` |
| 永久删除 | `⇧ ⌘ ⌫` | `Shift Delete` |
| 打开设置 | `⌘ ,` | `Ctrl ,` |

### 图片查看器

| 操作 | 快捷键 |
| --- | --- |
| 上一张 / 下一张 | `←` / `→`（也支持滚轮与触控板） |
| 第一张 / 最后一张 | `Home` / `End` |
| 显示 / 隐藏信息面板 | `I` |
| 移入回收站 | `⌘ ⌫`（macOS）/ `Delete` |
| 关闭 | `Esc`、`⌘ W` 或 `Space` |

### 文本编辑器

| 操作 | 快捷键 |
| --- | --- |
| 预览 / 退出预览 | 顶栏眼睛图标 |
| 关闭预览中的弹窗 | `Space` |
| 保存 | `⌘ S`（macOS）/ `Ctrl S` |
| 关闭 | `Esc` 或 `⌘ W`（macOS）/ `Ctrl W`（预览态先按 `Esc` 退出预览） |

## 联系作者

- 博客：<https://blog.xiaoz.org/>
- X：<https://x.com/xiaozblog>

## 许可证

[AGPL-3.0](LICENSE)
