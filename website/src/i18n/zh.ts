import type { Copy } from './types';

export const zh: Copy = {
  htmlLang: 'zh-CN',
  ogLocale: 'zh_CN',
  skipToContent: '跳到主要内容',

  nav: {
    features: '功能',
    screenshots: '截图',
    changelog: '更新日志',
    privacy: '隐私政策',
    github: 'GitHub 仓库',
    themeToLight: '切换到亮色主题',
    themeToDark: '切换到暗色主题',
    languageLabel: 'EN',
    languageAria: '切换到英文',
  },

  footer: {
    tagline:
      '原生、简洁、零 WebView 的桌面文件管理器。用 Go 与原生 GPU 渲染，把常用操作做得更顺手。',
    product: '产品',
    resources: '资源',
    download: '下载',
    changelog: '更新日志',
    privacy: '隐私政策',
    github: 'GitHub',
    issues: '问题反馈',
    license: 'AGPL-3.0 许可证',
    licenseLine: '以 AGPL-3.0 协议开源',
  },

  home: {
    metaTitle: 'ZFM · 原生、简洁、零 WebView 的桌面文件管理器',
    metaDescription:
      'ZFM 是一款原生、简洁、零 WebView 的桌面文件管理器：Go 与原生 GPU 渲染，内置图片查看器、文本编辑与 macOS OCR 文字提取。支持 macOS、Windows 与 Linux。',
    hero: {
      title1: '原生、简洁',
      title2a: '零 WebView 的',
      title2b: '文件管理器',
      subtitle1: 'Go + 原生 GPU 渲染，没有浏览器内核。',
      subtitle2: '内置图片查看器、文本编辑与 Markdown 预览，macOS 支持离线 OCR。',
      downloadWindows: '下载 Windows 版',
      downloadMacos: '下载 macOS 版',
      linux: 'Linux 版',
      size: '安装包小于 10 MB',
      platforms: 'macOS 13+ / Windows 10+ / Linux 64 位',
      free: '免费开源',
      noscriptBefore: '当前浏览器禁用了 JavaScript，可直接到',
      noscriptLink: 'GitHub Releases',
      noscriptAfter: '下载安装包。',
      screenshotAlt: 'ZFM 详细列表视图：左侧边栏、多标签页与文件列表',
    },
    features: {
      title: '原生、简洁，也更顺手',
      intro:
        '文件管理器是每天打开次数最多的应用之一。ZFM 用原生渲染和克制的界面，把常用操作放在顺手的位置。',
      cards: [
        {
          icon: 'device-desktop',
          title: '原生',
          body: 'Go + MyGo 直接调用 Metal / Direct3D 绘制界面，滚动、选中、拖拽都是系统级手感。',
        },
        {
          icon: 'hand-click',
          title: '简洁易用',
          body: '常用操作一眼可见，没有多级菜单，几乎没有学习成本。',
        },
        {
          icon: 'photo',
          title: '图片查看器',
          body: '双击或空格键预览、滚轮切图，随时查看尺寸与文件信息，也能直接删除。',
        },
        {
          icon: 'file-text',
          title: '文本编辑',
          body: '按空格键或通过鼠标右键菜单即可编辑文本与 Markdown 即时预览。',
        },
        {
          icon: 'music',
          title: '迷你音乐播放器',
          body: '内置迷你音乐播放器，鼠标移动到音频文件，按空格键即可触发，听音乐更方便。',
        },
        {
          icon: 'text-recognition',
          title: 'OCR（仅 macOS）',
          body: '调用系统 Vision 离线识别截图与扫描件里的文字，图片不会离开电脑。',
        },
        {
          icon: 'file-zip',
          title: '压缩包预览',
          body: '按空格键预览 zip、tar、tar.gz 等压缩包，挑需要的条目提取，或整包解压。',
        },
        {
          icon: 'layout-columns',
          title: '左右分栏',
          body: '一个标签页并排看两个目录，文件拖过去即移动，按住 Option 变复制。',
        },
        {
          icon: 'star',
          title: '个人收藏',
          body: '右键文件夹即可固定到侧边栏，下次一点就打开，还能改颜色和排序。',
        },
      ],
      more: '还有：多标签页 · 文件拖入拖出 · 搜索与过滤 · 接管访达（macOS） · 暗色 / 亮色主题',
    },
    screens: {
      blocks: [
        {
          title: '列表与网格，各取所需',
          body: '详细列表适合整理文件，网格视图适合翻图片和设计稿。缩略图按需在后台生成并缓存，大目录也不会因为加载预览而卡住。',
          bullets: [
            '支持暗色 / 亮色主题，跟随系统切换',
            '文件类型角标与系统原生图标',
            '键盘、鼠标与触控板操作都顺手',
          ],
          alt: 'ZFM 网格视图：图片缩略图与文件类型角标',
        },
        {
          title: '左右分栏，对照整理',
          body: '像整理桌面一样对照两个目录：复制、移动、逐层比较，不用在两个标签页之间来回切换。每个分栏都有自己的历史与选中状态。',
          bullets: [
            '单栏 / 双栏一键切换',
            '中键或 Ctrl 点击在新标签打开目录',
            '文件可拖到其他应用，也可以拖进来',
          ],
          alt: 'ZFM 左右分栏：同时浏览两个目录',
        },
        {
          title: '改两行字，不用再开一个应用',
          body: '内置文本编辑器支持查找、换行控制与编码显示；Markdown 可以边写边预览，临时改配置、记一段笔记，都可以在 ZFM 里完成。',
          bullets: [
            'Markdown 即时预览，代码块与表格正常渲染',
            '快捷关闭、保存与撤销',
            '大文件只做只读预览，不误改内容',
          ],
          alt: 'ZFM 内置文本编辑器与 Markdown 预览',
        },
        {
          title: '看图，顺手把字取出来',
          body: '双击图片即可预览，滚轮或方向键切换，随时查看尺寸与文件信息。在 macOS 上，还能调用系统 Vision 框架把截图、扫描件里的文字直接提取出来复制。',
          bullets: [
            '支持常见图片格式与 EXIF 方向',
            '查看器中可直接删除图片',
            '文字识别完全离线，图片不会离开电脑',
          ],
          alt: 'ZFM 内置图片查看器与 macOS OCR 文字提取',
        },
      ],
      ocrNote: 'OCR 仅 macOS',
    },
    faq: {
      title: '常见问题',
      items: [
        {
          q: 'ZFM 是免费的吗？',
          a: '是的。ZFM 以 AGPL-3.0 协议开源，下载即可使用，没有订阅、没有内购，也不限制任何功能。',
        },
        {
          q: '支持哪些系统？',
          a: '支持 macOS 13 Ventura 及以上（Apple 芯片与 Intel）、Windows 10 / 11 的 64 位版本，以及 Linux 64 位（glibc 发行版，需要 GTK 3）。',
        },
        {
          q: 'macOS 提示「无法验证开发者」怎么办？',
          a: '当前安装包尚未进行 Apple 开发者签名与公证，首次打开会被 Gatekeeper 拦截。在「应用程序」里右键点击 ZFM → 选择「打开」→ 再确认一次即可；也可以到「系统设置 → 隐私与安全性」里点击「仍要打开」。如果提示损坏，确认安装包来自官方 Releases 后，可在终端执行 sudo xattr -dr com.apple.quarantine /Applications/ZFM.app。',
        },
        {
          q: 'Windows 提示「Windows 已保护你的电脑」怎么办？',
          a: '点击「更多信息」→「仍要运行」。这是 SmartScreen 对未签名安装包的常规提醒，不影响正常使用。',
        },
        {
          q: '为什么「零 WebView」很重要？',
          a: '很多桌面应用会把整个 Chromium 打包进安装目录。ZFM 的界面由原生 GPU 直接绘制，没有浏览器内核：启动更快，也少了一大块安全攻击面。',
        },
        {
          q: '支持哪些压缩格式？',
          a: '压缩包预览与解压支持 zip、tar、tar.gz（.tgz）、tar.bz2、tar.xz 与单个 .gz；.7z、.rar 以及加密压缩包暂不支持。.tar.gz / .tar.bz2 超过 256 MB、.tar.xz 超过 64 MB 时不再列出包内目录，但仍可直接解压。',
        },
        {
          q: '内置 OCR 为什么只支持 macOS？',
          a: 'OCR 调用的是 macOS 自带的 Vision 框架，完全离线、无需下载模型。Windows 目前没有同等好用的系统级文字识别能力，我们不会为了一个功能把上百 MB 的模型塞进安装包。',
        },
        {
          q: 'ZFM 会读取或上传我的文件吗？',
          a: '不会。文件只在你的电脑上处理，OCR 也在本地完成。应用只会上报可关闭的匿名使用统计（版本、操作系统、架构等），其中不包含文件名、路径或文件内容。',
        },
        {
          q: '如何更新？',
          a: '点击窗口左下角的「更多」菜单 →「检查更新」，或直接下载最新版本覆盖安装；macOS 也可以从顶部 ZFM 菜单栏选择「检查更新」。Windows 便携版解压替换后即可使用。',
        },
        {
          q: '可以把 ZFM 设为默认的文件夹打开方式吗？',
          a: '可以。macOS 在「设置 → 系统集成」中开启「接管访达打开」，之后其他应用打开文件夹时会交给 ZFM。首次开启需要二次确认，也可以随时关闭。',
        },
      ],
      moreBefore: '还有别的问题？到 ',
      issues: 'GitHub Issues',
      moreMiddle: ' 提问，或先看看 ',
      changelog: '更新日志',
      moreAfter: '。',
    },
    cta: {
      title: '换一个更顺手的文件管理器',
      body: '免费开源，安装包小于 10 MB；没有 Electron / WebView 运行时，也不常驻后台。',
      downloadLinux: '下载 Linux 版',
      github: '在 GitHub 上查看源码 · AGPL-3.0',
    },
    structured: {
      os: 'macOS 13+, Windows 10+, Linux x64',
    },
  },

  dialog: {
    title: '下载 ZFM',
    close: '关闭下载弹窗',
    tabsLabel: '选择平台',
    latest: (version) => `最新版本 v${version}`,
    platformNotes: {
      windows: '适用于 Windows 10 / 11（64 位）',
      macos: '适用于 macOS 13 Ventura 及以上',
    },
    options: {
      'windows-setup': { label: '安装包', detail: '.exe' },
      'windows-portable': { label: '便携版', detail: '.zip · 解压即用，不写注册表' },
      'macos-arm64': { label: 'Apple 芯片', detail: '.dmg · M 系列芯片' },
      'macos-x64': { label: 'Intel 芯片', detail: '.dmg · x86_64' },
      'linux-deb-amd64': { label: 'Debian / Ubuntu', detail: '.deb · x86_64' },
      'linux-rpm-x64': { label: 'Fedora / RHEL', detail: '.rpm · x86_64' },
      'linux-tar-amd64': { label: '通用压缩包', detail: '.tar.gz · x86_64' },
    },
    recommended: '推荐',
    download: '下载',
    allVersions: '全部版本',
    freeOpenSource: '免费开源 · AGPL-3.0',
    fallback: '前往 GitHub Releases',
    windowsHint:
      '首次运行若出现「Windows 已保护你的电脑」，点「更多信息 → 仍要运行」即可。安装包与便携版功能一致，便携版解压后直接运行，不写注册表。',
    macosHint:
      '当前版本尚未进行 Apple 开发者签名与公证，首次打开请在「应用程序」里右键 ZFM → 打开，或到「系统设置 → 隐私与安全性」选择「仍要打开」。如果提示损坏，确认安装包来自官方 Releases 后，可在终端执行：',
    macosCommand: 'sudo xattr -dr com.apple.quarantine /Applications/ZFM.app',
    linuxHint:
      '适用于 64 位 glibc 发行版（Debian / Ubuntu / Fedora / Arch 等），运行需要 GTK 3。也可以下载 deb / rpm 后用 apt install ./… 或 dnf install ./… 直接安装；不确定选哪个时用下面的一行安装脚本：',
    linuxCommand:
      'curl -fsSL https://github.com/helloxz/zfm/releases/latest/download/install.sh | sh',
  },

  changelogPage: {
    metaTitle: '更新日志 · ZFM',
    metaDescription: 'ZFM 最近 10 个版本的更新记录：新增功能、体验优化与问题修复。',
    title: '更新日志',
    introBefore: (count) => `这里只展示最近 ${count} 个已发布版本，更早的记录可以在 `,
    introLink: 'GitHub Releases',
    introAfter: ' 查看。',
    latest: '最新',
    viewOnGithub: '在 GitHub 查看该版本',
    ctaTitle: '还没有安装 ZFM？',
    download: '下载最新版本',
    source: '在 GitHub 上查看源码',
  },

  privacyPage: {
    metaTitle: '隐私政策 · ZFM',
    metaDescription:
      'ZFM 的隐私政策：文件只在本地处理，匿名使用统计默认开启且可关闭，官网使用自建访问统计。',
    title: '隐私政策',
    updatedLabel: '最后更新',
    updatedDate: '2026-12-13',
    intro:
      'ZFM 是一个本地优先的桌面文件管理器。这份政策只说明两件事：ZFM 如何处理数据，以及官网如何处理访问数据。',
    summaryTitle: '简单来说',
    summary: [
      '你的文件默认只在你的电脑上处理，不会被上传（除非你主动配置并触发图床上传）。',
      '匿名使用统计默认开启，可在「设置 → 隐私」随时关闭。',
      '官网使用自建访问统计，不用于广告或跨站跟踪。',
    ],
    sections: [
      {
        title: '一、应用处理的数据',
        html: `<h3>文件与路径</h3>
<p>ZFM 只在本机读取你正在浏览的目录，用于显示列表、缩略图与文件信息。除你主动触发的图床上传外，文件名、路径和文件内容都不会被发送到任何服务器。</p>
<h3>本地设置</h3>
<p>主题、语言、视图模式、排序方式、隐藏文件开关、分栏状态与隐私设置等偏好保存在本地配置文件中，用于下次启动时恢复；若你启用了可选的 ImgURL 图床功能，API Token 与上传偏好会单独明文保存在本地配置目录的 <code>imgurl.json</code>（仅当前用户可读）中，你可以随时找到并删除它们。</p>
<h3>缓存</h3>
<p>图片缩略图与部分预览会缓存在本地，用于加快再次浏览。缓存可以随时删除，删除后会自动重建。</p>
<h3>本地日志</h3>
<p>ZFM 会在本机记录错误信息，以及你主动执行的复制、移动、删除操作的概要（路径、数量与错误文本），用于排查问题。日志只保存在本机，不包含文件内容，也不会被上传；你可以在左下角「更多」菜单的「操作日志」中查看和清除。</p>
<h3>剪贴板与文件操作</h3>
<p>只有在你主动复制、剪切、粘贴或拖放文件时，ZFM 才会读写系统剪贴板与对应的文件。</p>`,
      },
      {
        title: '二、匿名使用统计',
        html: `<p>为了评估安装量、日活设备数与版本分布，ZFM 会上报一组匿名数据。它默认开启，可以随时在「设置 → 隐私 → 匿名使用统计」关闭；关闭后不再产生任何上报。</p>`,
      },
      {
        title: '三、其他网络访问',
        html: `<ul>
<li><strong>检查更新</strong>：手动检查更新时，应用会访问 GitHub Releases 获取版本信息。</li>
<li><strong>文字识别（OCR）</strong>：仅 macOS，调用系统自带的 Vision 框架在本地完成，图片不会离开你的电脑。</li>
<li><strong>图床上传（ImgURL，默认关闭）</strong>：仅当你主动在「图床设置」中填写 Token 并启用，或点击获取相册 / 右键上传图片时，应用才会向 <code>imgurl.org</code> 发送 API 请求及你所选的图片文件，适用 ImgURL 的服务与隐私条款。</li>
<li>除此之外，ZFM 不会主动联网。</li>
</ul>`,
      },
      {
        title: '四、官网',
        html: `<ul>
<li>本站使用自建访问统计，用于了解页面访问量。统计不用于广告投放，也不会跨站跟踪你。</li>
<li>本站不使用 Cookie 做广告追踪；主题偏好保存在浏览器的 localStorage 中，只用于记住你的选择。</li>
<li>页面不加载第三方字体；除上述统计脚本外，不引入其他第三方脚本。</li>
<li>本站托管在 Cloudflare Pages。作为基础设施服务商，Cloudflare 可能记录基础访问日志（如 IP、浏览器标识、访问时间）用于安全防护与流量统计，适用 Cloudflare 的隐私政策。</li>
<li>下载链接指向 GitHub Releases，点击下载后适用 GitHub 的隐私声明。</li>
</ul>`,
      },
      {
        title: '五、政策更新与联系方式',
        html: `<p>如果这份政策发生变化，我们会更新本页顶部的日期。对本政策有疑问，可以在 <a href="https://github.com/helloxz/zfm/issues" target="_blank" rel="noopener nofollow">GitHub Issues</a> 留言。</p>`,
      },
    ],
  },
};
