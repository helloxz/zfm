import type { Lang } from '../i18n/types';

/** 官网更新日志数据：只收录已经发布的版本，文案对齐仓库根目录的 CHANGELOG.md。 */
export type ChangeKind = 'added' | 'improved' | 'fixed' | 'changed';

export type LocalizedText = { zh: string; en: string };

export type Change = {
  kind: ChangeKind;
  text: LocalizedText;
};

export type ReleaseNote = {
  version: string;
  /** YYYY-MM-DD */
  date: string;
  url: string;
  summary: LocalizedText;
  changes: Change[];
};

export const CHANGE_LABELS: Record<Lang, Record<ChangeKind, string>> = {
  zh: { added: '新增', improved: '优化', fixed: '修复', changed: '调整' },
  en: { added: 'Added', improved: 'Improved', fixed: 'Fixed', changed: 'Changed' },
};

export const RELEASE_NOTES: ReleaseNote[] = [
  {
    version: '0.3.1',
    date: '2026-12-07',
    summary: {
      zh: '文件拖放、Markdown 预览与更原生的标签菜单',
      en: 'File drag and drop, Markdown preview and native tab menus',
    },
    url: 'https://github.com/helloxz/zfm/releases/tag/v0.3.1',
    changes: [
      {
        kind: 'added',
        text: {
          zh: '文件支持拖入与拖出，可直接拖到其他应用',
          en: 'Drag files in and out, including into other apps',
        },
      },
      { kind: 'added', text: { zh: '内置 Markdown 预览', en: 'Built-in Markdown preview' } },
      {
        kind: 'improved',
        text: {
          zh: '根路径隐藏核心系统目录，显示名称更贴近系统语义',
          en: 'Hide core system folders at the root and use system-style names',
        },
      },
      {
        kind: 'changed',
        text: { zh: '标签栏右键菜单改为原生菜单', en: 'Native context menu for the tab bar' },
      },
      {
        kind: 'changed',
        text: { zh: '换行设置支持记忆', en: 'Remember the word-wrap setting' },
      },
      { kind: 'changed', text: { zh: '更新应用图标', en: 'New app icon' } },
    ],
  },
  {
    version: '0.3.0',
    date: '2026-12-07',
    summary: {
      zh: '左右分栏、内置 OCR 与更完整的标签操作',
      en: 'Split view, built-in OCR and more complete tab controls',
    },
    url: 'https://github.com/helloxz/zfm/releases/tag/v0.3.0',
    changes: [
      {
        kind: 'added',
        text: {
          zh: '支持左右分栏，可并排浏览两个目录',
          en: 'Split view for browsing two folders side by side',
        },
      },
      {
        kind: 'added',
        text: { zh: 'macOS 内置 OCR 文字提取', en: 'Built-in OCR text extraction on macOS' },
      },
      {
        kind: 'added',
        text: {
          zh: '鼠标中键或 Ctrl 点击可在新标签打开目录',
          en: 'Middle-click or Ctrl-click opens a folder in a new tab',
        },
      },
      {
        kind: 'added',
        text: {
          zh: '标签页支持中键关闭与右键菜单',
          en: 'Close tabs with a middle click, and use a context menu',
        },
      },
      {
        kind: 'added',
        text: {
          zh: '图片查看器支持直接删除图片',
          en: 'Delete images directly from the viewer',
        },
      },
      {
        kind: 'fixed',
        text: {
          zh: '复制文件后可粘贴到外部应用',
          en: 'Paste copied files into other apps',
        },
      },
      {
        kind: 'fixed',
        text: {
          zh: '列表视图无法新建文件与文件夹',
          en: 'Creating files and folders in list view',
        },
      },
      {
        kind: 'changed',
        text: { zh: 'MyGo 框架升级至 v0.11.1', en: 'Upgraded MyGo to v0.11.1' },
      },
    ],
  },
  {
    version: '0.2.0',
    date: '2026-12-07',
    summary: {
      zh: '接管访达打开、缩略图与属性面板',
      en: 'Finder takeover, thumbnails and a properties panel',
    },
    url: 'https://github.com/helloxz/zfm/releases/tag/v0.2.0',
    changes: [
      {
        kind: 'added',
        text: {
          zh: '可接管访达打开文件夹，作为默认文件查看器',
          en: 'Optionally take over folder opening from Finder',
        },
      },
      {
        kind: 'added',
        text: { zh: '右键属性面板，查看文件详细信息', en: 'Properties panel with detailed file info' },
      },
      {
        kind: 'added',
        text: {
          zh: '文件列表与网格支持图片缩略图',
          en: 'Image thumbnails in list and grid views',
        },
      },
      {
        kind: 'added',
        text: { zh: 'Windows 显示 .exe 的真实图标', en: 'Real .exe icons on Windows' },
      },
      {
        kind: 'added',
        text: {
          zh: '手动编辑路径时提供下拉候选',
          en: 'Path suggestions while editing the path',
        },
      },
      {
        kind: 'improved',
        text: {
          zh: '个人收藏不再固定目录，而是动态读取系统位置',
          en: 'Favorites are read from system locations instead of being hard-coded',
        },
      },
      {
        kind: 'improved',
        text: { zh: '图片查看器展示方式', en: 'Image viewer presentation' },
      },
      {
        kind: 'improved',
        text: {
          zh: '内存与性能优化，文本编辑器支持快捷关闭',
          en: 'Memory and performance work, plus a quick-close shortcut for the editor',
        },
      },
      {
        kind: 'changed',
        text: {
          zh: '调整默认文件排序方式与配置文件名称',
          en: 'Changed the default sort order and config file name',
        },
      },
    ],
  },
  {
    version: '0.1.0',
    date: '2026-12-07',
    summary: { zh: '首个公开版本', en: 'First public release' },
    url: 'https://github.com/helloxz/zfm/releases/tag/v0.1.0',
    changes: [
      {
        kind: 'added',
        text: {
          zh: '轻量、原生、零 WebView 的桌面文件管理器',
          en: 'A lightweight, native, zero-WebView desktop file manager',
        },
      },
      {
        kind: 'added',
        text: {
          zh: '多标签、详细列表与网格视图',
          en: 'Tabs, detailed list and grid views',
        },
      },
      {
        kind: 'added',
        text: {
          zh: '暗色 / 亮色主题与中英文界面',
          en: 'Dark and light themes, plus a bilingual interface',
        },
      },
      {
        kind: 'added',
        text: {
          zh: '内置文本编辑器与图片查看器',
          en: 'Built-in text editor and image viewer',
        },
      },
      {
        kind: 'added',
        text: {
          zh: '关于页面与应用内检查更新',
          en: 'About page and in-app update checks',
        },
      },
      { kind: 'added', text: { zh: '同时支持 macOS 与 Windows', en: 'macOS and Windows support' } },
    ],
  },
];

/** 官网只展示最近 10 个版本。 */
export const RECENT_RELEASE_NOTES = RELEASE_NOTES.slice(0, 10);
