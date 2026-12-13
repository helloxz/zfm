package main

import (
	"context"
	"log"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
	// 链接 MyGo 内置控件、原生对话框与菜单角色的简体中文文案；
	// 未导入时其内置文案回退英文，并在每次启动时打印提示。
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/plugins/updater/native"
	"github.com/egoist/mygo/ui"

	"zfm/internal/applog"
	"zfm/internal/config"
	"zfm/internal/core"
	"zfm/internal/i18n"
	"zfm/internal/imgurl"
	"zfm/internal/platform"
	"zfm/internal/telemetry"
	"zfm/internal/theme"
	zfmui "zfm/internal/ui"
)

func main() {
	paths, pathsErr := config.ResolvePaths()
	// 本地日志：只记录 warning / error 与复制、移动、删除的操作概要，仅存本机，
	// 可在左下角「更多」菜单的「操作日志」查看。
	// 初始化失败（目录不可写）时自动退化为纯内存日志，不影响任何功能。
	if pathsErr == nil {
		closeLog, logErr := applog.Init(applog.Options{Dir: paths.LogDir})
		defer closeLog()
		if logErr != nil {
			log.Printf("zfm: log file unavailable, memory only: %v", logErr)
		}
	}
	// 主线程 panic：先写入日志并 flush，再按原语义继续崩溃（系统仍会生成崩溃报告）。
	defer func() {
		if r := recover(); r != nil {
			applog.Panic("main", r)
			log.Printf("zfm: panic: %v", r)
			panic(r)
		}
	}()

	settingsPath := ""
	if pathsErr == nil {
		settingsPath = paths.SettingsPath
	}
	settings := config.LoadFrom(settingsPath)

	state := core.NewAppState()
	// 注入缓存根目录（图片缩略图、Markdown 预览网络图片等）；解析失败时保持为空，相关功能退化为不落盘。
	if pathsErr == nil {
		state.CacheDir = paths.CacheDir
	}
	// 应用持久化偏好；首屏目录此时正在后台扫描，DrainAsync 会在结果落地时自动按最新设置过滤与排序，无需取消重扫磁盘。
	config.Apply(state, settings)
	// 个人收藏独立存储：文件损坏时保留原件（改名为 .bad）后以空列表启动，绝不静默覆盖用户数据。
	var sessionPath string
	if pathsErr == nil {
		bookmarks, err := config.LoadBookmarks(paths.BookmarksPath)
		if err != nil {
			applog.Error("bookmarks.json unreadable (quarantined)", err.Error())
			_ = config.QuarantineBookmarks(paths.BookmarksPath)
		}
		state.SetBookmarks(bookmarks)

		// ImgURL 图床独立配置（imgurl.json，0600 权限，明文保存 Token）：未配置时不创建文件，损坏时隔离备份为 .bad。
		imgURLCfg, err := config.LoadImgURL(paths.ImgURLPath)
		if err != nil {
			applog.Error("imgurl.json unreadable (quarantined)", err.Error())
			_ = config.QuarantineImgURL(paths.ImgURLPath)
		}
		state.SetImgURLConfig(imgURLCfg)

		// 跨平台「最近打开」文件历史独立存储于 DataDir/recent.json：损坏时保留原件（.bad）并从空列表启动。
		recentItems, err := config.LoadRecent(paths.RecentPath)
		if err != nil {
			applog.Error("recent.json unreadable (quarantined)", err.Error())
			_ = config.QuarantineRecent(paths.RecentPath)
		}
		state.SetRecentItems(recentItems)

		// 仅在用户显式开启「恢复上次打开的标签页」时读取 session.json，默认关闭对启动零开销。
		sessionPath = paths.SessionPath
		if state.RestoreTabs {
			sess, err := config.LoadSession(sessionPath)
			if err != nil {
				applog.Error("session.json unreadable", err.Error())
			} else if len(sess.Tabs) > 0 {
				state.RestoreSession(sess)
			}
		}
	}
	sessionStore := newSessionPersistence(sessionPath, 500*time.Millisecond)

	appView := zfmui.NewAppView(state, syncNativeTheme)
	// 启动时缓存版本号，供设置/关于弹窗在渲染帧零 I/O 读取（打包版取 bundle 版本，开发版为空时显示 dev）
	appView.AppVersion = mygo.App.Version()

	// 匿名使用统计：仅打包发行版启用。
	// 开发版（go tool mygo dev）版本号为空且目录隔离，直接不创建上报器，避免热重载反复上报污染数据。
	var stats *telemetry.Reporter
	if pathsErr == nil && !paths.IsDev && appView.AppVersion != "" {
		stats = telemetry.New(telemetry.Options{
			Version:   appView.AppVersion,
			StatePath: filepath.Join(paths.DataDir, "analytics.json"),
			OSVersion: platform.OSVersion(),
			Enabled:   settings.AnonymousStats,
		})
	}

	// 声明本应用支持简体中文与英文，避免 MyGo 宿主默认仅按英文初始化系统菜单与原生对话框
	mygo.App.SetLanguages("zh-Hans", "en")

	var (
		appReady    bool
		appliedLang i18n.Lang
		appMenu     *mygo.Menu
		mainWin     *mygo.Window
	)

	// bringMainWindowToFront 确保外部「打开文件夹 / 在访达中显示」触发时，
	// 无论 ZFM 当前处于后台、Cmd+H 隐藏还是最小化到程序坞，都能立即恢复并置前聚焦。
	bringMainWindowToFront := func() {
		if mygo.App.IsHidden() {
			mygo.App.Show()
		}
		if mainWin != nil {
			if mainWin.IsMinimized() {
				mainWin.Restore()
			}
			mainWin.Focus()
		}
		mygo.App.Focus()
		if mainWin != nil {
			mainWin.Invalidate()
		}
	}

	// 系统与其他应用的「打开文件夹 / 在访达中显示」会以文件或目录路径送达本应用。
	// 必须在 Run 之前注册：冷启动时首个打开请求会随进程启动一并送达。
	var bootOpens []string
	mygo.App.OnOpenFile(func(path string) {
		if !appReady {
			bootOpens = append(bootOpens, path)
			return
		}
		// 仅入队：同一帧内的多条请求（多选 Reveal）会合并为最少的标签页
		state.EnqueueExternalOpen(path)
		bringMainWindowToFront()
	})

	syncNativeLocaleAndMenu := func() {
		if !appReady {
			return
		}
		appliedLang = state.Lang
		mygo.App.SetLocale(localeTagForLang(state.Lang))
		// 仅在 macOS 安装顶部系统菜单栏，避免 Windows 无边框窗口额外出现传统菜单栏
		if runtime.GOOS == "darwin" {
			appMenu = buildAppMenu(mygo.App.Name(), state, appView)
			mygo.App.SetMenu(appMenu)
		}
	}

	// 设置变更时实时同步系统语言/原生菜单栏，并在后台串行落盘（零阻塞 UI 线程）
	var saveMu sync.Mutex
	prevRestoreTabs := state.RestoreTabs
	state.SetOnPrefsChange(func() {
		// 匿名统计开关即时生效：关闭后不再产生任何请求，打开时若满足条件会立即补报一次
		if stats != nil {
			stats.SetEnabled(state.AnonymousStats)
		}
		// 恢复上次标签页开关联动：开启时立即记下当前会话，关闭时清理残留 session.json
		if state.RestoreTabs != prevRestoreTabs {
			prevRestoreTabs = state.RestoreTabs
			if state.RestoreTabs {
				sessionStore.SaveNowAsync(state.SessionSnapshot())
			} else {
				sessionStore.ClearAsync()
			}
		}
		if appReady {
			if state.Lang != appliedLang {
				syncNativeLocaleAndMenu()
			} else if appMenu != nil {
				syncNativeMenuChecks(appMenu, state)
			}
		}
		if settingsPath == "" {
			return
		}
		snap := config.Snapshot(state)
		go func() {
			saveMu.Lock()
			defer saveMu.Unlock()
			_ = config.SaveTo(settingsPath, snap)
		}()
	})

	// 个人收藏单独落盘到 bookmarks.json：与全局设置解耦，改颜色或拖拽排序不必重写整个 settings.json。
	// 用「最新快照 + 单写入协程」串行合并写入：连续快速操作只落盘最终状态，且不会出现旧快照覆盖新状态。
	var bookmarksPath string
	if pathsErr == nil {
		bookmarksPath = paths.BookmarksPath
	}
	var (
		bookmarksSaveMu      sync.Mutex
		bookmarksPendingSnap []core.Bookmark
		bookmarksHasPending  bool
		bookmarksSaving      bool
	)
	state.SetOnBookmarksChange(func() {
		if bookmarksPath == "" {
			return
		}
		// 快照必须在主线程取好，后台协程只负责写盘，不读 AppState。
		snap := state.BookmarkSnapshot()
		bookmarksSaveMu.Lock()
		bookmarksPendingSnap = snap
		bookmarksHasPending = true
		if bookmarksSaving {
			bookmarksSaveMu.Unlock()
			return
		}
		bookmarksSaving = true
		bookmarksSaveMu.Unlock()

		go func() {
			for {
				bookmarksSaveMu.Lock()
				// 注意：空列表是合法状态（删掉最后一条收藏），必须落盘，不能用 nil 判断是否有待写数据。
				if !bookmarksHasPending {
					bookmarksSaving = false
					bookmarksSaveMu.Unlock()
					return
				}
				next := bookmarksPendingSnap
				bookmarksHasPending = false
				bookmarksSaveMu.Unlock()
				if err := config.SaveBookmarks(bookmarksPath, next); err != nil {
					applog.Error("save bookmarks.json", err.Error())
				}
			}
		}()
	})

	// ImgURL 图床设置单独落盘到 imgurl.json（0600 权限），同样采用「最新快照 + 单写入协程」零阻塞写盘。
	var imgURLPath string
	if pathsErr == nil {
		imgURLPath = paths.ImgURLPath
	}
	var (
		imgURLSaveMu      sync.Mutex
		imgURLPendingSnap imgurl.Config
		imgURLHasPending  bool
		imgURLSaving      bool
	)
	state.SetOnImgURLChange(func() {
		if imgURLPath == "" {
			return
		}
		snap := state.ImgURLConfigSnapshot()
		imgURLSaveMu.Lock()
		imgURLPendingSnap = snap
		imgURLHasPending = true
		if imgURLSaving {
			imgURLSaveMu.Unlock()
			return
		}
		imgURLSaving = true
		imgURLSaveMu.Unlock()

		go func() {
			for {
				imgURLSaveMu.Lock()
				if !imgURLHasPending {
					imgURLSaving = false
					imgURLSaveMu.Unlock()
					return
				}
				next := imgURLPendingSnap
				imgURLHasPending = false
				imgURLSaveMu.Unlock()
				if err := config.SaveImgURL(imgURLPath, next); err != nil {
					applog.Error("save imgurl.json", err.Error())
				}
			}
		}()
	})

	// 「最近打开」单独落盘到 recent.json：同样使用「最新快照 + 单写入协程」串行合并写入，零阻塞 UI 线程。
	// recentFileMu 串行保护磁盘写入，防止后台保存协程与退出时的同步 Flush 并发写同一个 .tmp 文件，
	// 并保证最终落盘的一定是最新快照（锁序固定为 recentFileMu -> recentSaveMu，正常回调仅短拿 recentSaveMu）。
	var recentPath string
	if pathsErr == nil {
		recentPath = paths.RecentPath
	}
	var (
		recentFileMu      sync.Mutex
		recentSaveMu      sync.Mutex
		recentPendingSnap []core.RecentItem
		recentHasPending  bool
		recentSaving      bool
	)
	state.SetOnRecentChange(func() {
		if recentPath == "" {
			return
		}
		snap := state.RecentSnapshot()
		recentSaveMu.Lock()
		recentPendingSnap = snap
		recentHasPending = true
		if recentSaving {
			recentSaveMu.Unlock()
			return
		}
		recentSaving = true
		recentSaveMu.Unlock()

		go func() {
			for {
				recentFileMu.Lock()
				recentSaveMu.Lock()
				if !recentHasPending {
					recentSaving = false
					recentSaveMu.Unlock()
					recentFileMu.Unlock()
					return
				}
				next := recentPendingSnap
				recentHasPending = false
				recentSaveMu.Unlock()

				if err := config.SaveRecent(recentPath, next); err != nil {
					applog.Error("save recent.json", err.Error())
				}
				recentFileMu.Unlock()
			}
		}()
	})
	flushRecentSync := func() {
		if recentPath == "" {
			return
		}
		snap := state.RecentSnapshot()
		recentFileMu.Lock()
		defer recentFileMu.Unlock()
		recentSaveMu.Lock()
		recentHasPending = false
		recentSaveMu.Unlock()
		if err := config.SaveRecent(recentPath, snap); err != nil {
			applog.Error("save recent.json", err.Error())
		}
	}

	state.SetOnSessionChange(func() {
		if !state.RestoreTabs {
			return
		}
		sessionStore.ScheduleSave(state.SessionSnapshot())
	})

	mygo.App.OnBeforeQuit(func(_ *mygo.QuitEvent) {
		flushRecentSync()
		sessionStore.FlushSync(state.RestoreTabs, state.SessionSnapshot())
	})

	mygo.App.WhenReady(func() {
		appReady = true
		// 启动时同步持久化主题、宿主语言与 macOS 双语系统菜单栏
		syncNativeTheme(state.ThemeMode)
		syncNativeLocaleAndMenu()
		// 注入 MyGo 原生系统回收站、文件图标、菜单应用图标、剪贴板与已安装应用枚举实现
		platform.SetTrashHandler(mygo.Shell.TrashItem)
		platform.SetFileIconHandler(mygo.Shell.FileIcon)
		platform.SetTypeIconHandler(mygo.Shell.TypeIcon)
		zfmui.SetMenuIconBuilder(func(data []byte) (ui.MenuIcon, error) {
			return mygo.NewMenuIcon(data, false)
		})
		// 系统拿不到正确图标时（如 Windows 终端为应用执行别名）回退内嵌 Tabler 矢量图标；
		// template=true 让图标跟随菜单文字色，与系统菜单的模板图标行为一致。
		zfmui.SetMenuIconSVGBuilder(func(svg *ui.SVG) (ui.MenuIcon, error) {
			return mygo.NewMenuIconSVG(svg, true)
		})
		platform.SetClipboardTextHandler(func(text string) error {
			mygo.Clipboard.WriteText(text)
			return nil
		})
		// 注入系统文件剪贴板读写：让 Cmd+C/X 的文件能被访达、微信等外部应用粘贴，
		// 同时支持把外部应用复制的文件粘贴进 zfm（macOS 原生即时写 NSURL / 大批量写 NSFilenamesPboardType
		// 避免懒加载回调回打主线程，Windows 写 CF_HDROP，Linux 写 text/uri-list）。
		platform.InstallNativeClipboardFilesHandler(func(paths []string) error {
			return mygo.Clipboard.WriteFiles(paths...)
		}, mygo.Clipboard.ReadFiles)
		platform.SetInstalledAppsHandler(func() ([]platform.InstalledApp, error) {
			raw, err := mygo.Shell.InstalledApps()
			if err != nil {
				return nil, err
			}
			out := make([]platform.InstalledApp, len(raw))
			for i, a := range raw {
				out[i] = platform.InstalledApp{Name: a.Name, ID: a.ID, Path: a.Path}
			}
			return out, nil
		})

		// StateKey 令 MyGo 记忆窗口位置、尺寸与最大化/全屏状态（用户数据目录的 window-state.json）
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:                "ZFM",
			Width:                1280,
			Height:               800,
			MinWidth:             1120,
			MinHeight:            720,
			StateKey:             "main",
			TitleBarStyle:        mygo.TitleBarHidden,
			TitleBarHeight:       42,
			TrafficLightPosition: &mygo.Point{X: 14, Y: 14},
			BackgroundColor:      "light-dark(#ffffff, #1e1e22)",
			Content:              ui.View(appView.View),
		})
		mainWin = win
		win.OnClose(func(_ *mygo.CloseEvent) {
			flushRecentSync()
			sessionStore.FlushSync(state.RestoreTabs, state.SessionSnapshot())
		})
		// 注入「打开方式 → 其他…」应用选择对话框：
		// macOS 直接使用 platform 层原生 NSOpenPanel（显式传 UTType com.apple.application，
		// 避免经由文件扩展名 "app" 推导 UTType 时因默认要求符合 public.data 导致所有 .app 变灰）；
		// 其他平台继续复用 MyGo 原生文件选择对话框。
		if runtime.GOOS != "darwin" {
			platform.SetPickOpenWithAppHandler(func(title string) (string, error) {
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
					Parent: win,
					Title:  title,
				})
				if err != nil || len(paths) == 0 {
					return "", err
				}
				return paths[0], nil
			})
		}
		// 后台目录扫描完成后，通过无锁合并的 Invalidate 唤醒主线程重绘
		state.SetOnWake(win.Invalidate)
		// 启动当前可见面板的单层目录监听（仅盯当前激活标签页的 1~2 个可见目录，零轮询、无 CGO）
		if err := state.StartDirWatch(); err != nil {
			applog.Warn("directory watch unavailable, fallback to focus refresh: " + err.Error())
		}
		// 宿主图标与已安装应用处理器就绪后异步刷新一次，以获取完整列表并预热菜单应用图标
		state.RefreshOpenInTargetsAsync()
		state.RefreshInstalledAppsAsync()
		// 冷启动携带的打开请求：复用初始标签页，避免多出一个停留在首页的空白标签，并确保窗口置前
		if len(bootOpens) > 0 {
			state.OpenExternalPathsAtLaunch(bootOpens)
			bootOpens = nil
			bringMainWindowToFront()
		}
		// 以系统实际状态回读「接管访达打开」开关（用户可能在访达「显示简介」里改了回去）
		state.RefreshSystemFileViewerAsync()
		// 后台复查一次收藏目录是否仍存在（≤20 次 stat），失效项只置灰、不自动删除
		state.RefreshBookmarkAvailabilityAsync()
		// 若启动初始目录在窗口挂载前已完成，主动请求首帧同步
		win.Invalidate()
	})

	// 启用 MyGo 原生更新窗口：后台定期检查更新，同时由关于页与 macOS 菜单触发手动检查。
	// 开发版/未配置 updates 的构建会安全降级为“更新不可用”，不会阻塞应用启动。
	mygo.Use(native.Plugin)
	appView.OnCheckUpdates = updater.CheckForUpdates

	// 匿名使用统计在后台单 goroutine 运行：就绪后先判断一次，此后每小时判断一次是否该上报；
	// 进程退出不等待在途请求（最坏情况丢一条统计，不影响任何功能）。
	if stats != nil {
		go stats.Run(context.Background())
	}

	defer func() {
		flushRecentSync()
		sessionStore.FlushSync(state.RestoreTabs, state.SessionSnapshot())
		state.Close()
	}()
	if err := mygo.App.Run(); err != nil {
		applog.Error("app run failed", err.Error())
		applog.Sync()
		log.Fatal(err)
	}
}

// syncNativeTheme 将应用内手动切换的主题同步给宿主窗口（确保 Windows 窗口按钮与 macOS 外观一致）。
func syncNativeTheme(mode theme.Mode) {
	switch mode {
	case theme.ModeDark:
		mygo.Theme.SetSource(mygo.ThemeDark)
	case theme.ModeLight:
		mygo.Theme.SetSource(mygo.ThemeLight)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}
