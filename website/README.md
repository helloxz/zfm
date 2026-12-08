# ZFM 官网

ZFM 官网源码（Astro + Tailwind CSS v4，纯静态），部署在 Cloudflare Pages：<https://zfm.xphub.dev>。

## 本地开发

要求：

- Node.js **≥ 22.23.4**（Astro 7 的最低版本）
- pnpm **9.12.2**（与 Cloudflare Pages 项目里配置的 `PNPM_VERSION` 保持一致）

```bash
cd website
pnpm install
pnpm dev      # http://localhost:4321
pnpm build    # 输出到 website/dist
pnpm preview  # 预览构建结果
```

> 首次在旧版 Node 上运行会直接报错退出，用 `nvm use`（仓库内已提供 `.nvmrc`）或升级 Node 即可。

## 目录结构

```
website/
├── astro.config.mjs        # site、sitemap、Tailwind v4 Vite 插件
├── public/                 # favicon、og.png、robots.txt、Cloudflare _headers
└── src/
    ├── assets/shots/       # 由 Go 生成的 2x 应用截图（暗 / 亮各一套）
    ├── components/         # 头部、页脚、下载弹窗、窗口截图框
    ├── content/            # 更新日志（中英文）
    ├── i18n/               # 中英文文案与共享类型
    ├── layouts/            # SEO / OG / JSON-LD / 页面骨架
    ├── lib/                # 站点常量、版本与下载地址、图标、日期格式化
    └── pages/              # 中文页面、404 与 en/ 英文页面
```

## 主题切换

- 颜色全部收敛为 `src/styles/global.css` 里的语义 token（surface / line / fg / accent 等），`<html data-theme="dark|light">` 切换，组件里不写 `dark:` 分支。
- 默认跟随系统外观，手动切换后写入 `localStorage` 的 `zfm-theme`；`src/layouts/BaseLayout.astro` 在首屏前内联设置主题，避免闪白。
- 产品截图为暗色 / 亮色两套，`WindowShot.astro` 同时渲染，由 CSS 按主题显示其中一套；首屏的两张都会预载，其余按需加载。
- 隐私政策里关于 localStorage 的说明与此行为绑定，改主题存储方式时要同步修改 `src/pages/privacy.astro`。

## 中英文

- 中文是默认语言：`/`、`/changelog/`、`/privacy/`；英文在 `/en/` 下，页面共用 `src/components/*Page.astro`，通过 `lang` 切换文案。
- 界面文案集中在 `src/i18n/zh.ts` 与 `src/i18n/en.ts`（同一份 `Copy` 类型），更新日志在 `src/content/changelog.ts` 的 `zh` / `en` 字段；改一处必须同步另一处。
- 顶部语言按钮在当前页面之间切换（`/changelog/` ↔ `/en/changelog/`）；`BaseLayout` 输出 canonical、hreflang（`zh-CN` / `en` / `x-default`）以及对应语言的 OG 图。
- 分享图由 `pnpm shots` 同时生成 `og.png` 与 `og-en.png`。

## 访问统计

`BaseLayout` 在**生产构建**中加载 `https://tj.rss.ink/custom.js`（带 `data-website-id`），开发服务器不加载，避免污染统计。新增或更换统计脚本时，必须同步更新中英文隐私政策（`src/i18n/zh.ts` / `en.ts` 的 `privacyPage`）。

## 下载链接是怎么来的

`src/lib/release.ts` 从仓库根目录的 `mygo.json` 读取版本号，再按发布产物的固定命名拼接 GitHub Releases 地址：

```
https://github.com/helloxz/zfm/releases/download/v{version}/zfm-setup-{version}-amd64.exe
https://github.com/helloxz/zfm/releases/download/v{version}/zfm-{version}-windows-amd64-portable.zip
https://github.com/helloxz/zfm/releases/download/v{version}/zfm-{version}-arm64.dmg
https://github.com/helloxz/zfm/releases/download/v{version}/zfm-{version}-amd64.dmg
```

- 构建不请求 GitHub API，也不需要 Token；发布时间取自 `src/content/changelog.ts` 中对应版本的日期（没有则只显示版本号）。
- **产物命名是一份契约**：改 `.github/workflows/release.yml` 里的文件名时必须同步修改 `release.ts`，否则链接会 404。
- 构建需要能读到仓库根目录的 `mygo.json`：Cloudflare Pages 的 Root directory 设为 `website` 时 `cwd` 正确；本地在 `website/` 下执行 `pnpm build` 即可。
- 版本号 bump 之后、CI 上传产物之前的几分钟内，链接会暂时不可用。建议把版本号提交放在发版流程靠后的位置，或接受这个窗口。

## 截图生成

截图由 MyGo 的无头渲染器真实渲染（2x），不是手工拼接：

```bash
cd website
pnpm shots
```

等价于在仓库根目录执行：

```bash
ZFM_WEBSITE_SHOTS=1 go test ./internal/ui -run TestWebsiteShots -count=1 -v
```

- 演示目录在 `/Users/Shared/设计素材`，由测试独占创建、结束自动删除，因此截图里不会出现本机用户名。
- 每个场景各输出暗色 / 亮色两张（`list` / `grid` / `split` / `editor` / `ocr`），网站根据当前主题切换显示；`public/og.png` 使用暗色首屏截图。
- 输出到 `src/assets/shots/*.png` 与分享图 `public/og.png`，两者都需要一起提交。
- 仅在 macOS 上生成（依赖系统中文字体与 macOS OCR 渲染）。
- 修改了应用界面后重新跑一次，避免官网截图与实际版本不一致。

## Cloudflare Pages 配置

| 配置项          | 值                         |
| --------------- | -------------------------- |
| Root directory  | `website`                  |
| Build command   | `pnpm build`               |
| Output directory| `dist`                     |
| `PNPM_VERSION`  | `9.12.2`                   |
| `NODE_VERSION`  | `22.23.4`（或更高）         |

`PNPM_VERSION` 必须显式设置：Cloudflare Pages 的 v3 构建镜像不会从 `package.json` 或 lockfile 推断 pnpm 版本。

官网在每次推送 `main` 时由 Cloudflare Pages 自动重建；发版时的版本号提交会顺带触发一次构建。

## 内容维护

- **更新日志**：`src/content/changelog.ts`，只收录已发布版本，文案与仓库根目录的 `CHANGELOG.md` 保持一致；页面最多展示最近 10 个版本。
- **隐私政策**：`src/pages/privacy.astro`。修改应用的数据行为（例如匿名统计的字段或开关位置）时要同步修改。
- **下载弹窗提示**：`src/components/DownloadDialog.astro`。macOS 未签名、Windows SmartScreen 的说明写在这里和首页 FAQ 中。
