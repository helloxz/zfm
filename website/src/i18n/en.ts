import type { Copy } from './types';

export const en: Copy = {
  htmlLang: 'en',
  ogLocale: 'en_US',
  skipToContent: 'Skip to content',

  nav: {
    features: 'Features',
    screenshots: 'Screenshots',
    changelog: 'Changelog',
    privacy: 'Privacy',
    github: 'GitHub repository',
    themeToLight: 'Switch to light theme',
    themeToDark: 'Switch to dark theme',
    languageLabel: '中文',
    languageAria: 'Switch to Chinese',
  },

  footer: {
    tagline:
      'A native, minimal, zero-WebView desktop file manager. Built with Go and native GPU rendering.',
    product: 'Product',
    resources: 'Resources',
    download: 'Download',
    changelog: 'Changelog',
    privacy: 'Privacy',
    github: 'GitHub',
    issues: 'Report an issue',
    license: 'AGPL-3.0 license',
    licenseLine: 'Released under AGPL-3.0',
  },

  home: {
    metaTitle: 'ZFM · A native, minimal, zero-WebView file manager',
    metaDescription:
      'ZFM is a native, minimal desktop file manager with no webview: built with Go and native GPU rendering, with a built-in image viewer, text editor and offline OCR on macOS. Available for macOS, Windows and Linux.',
    hero: {
      title1: 'Native, minimal',
      title2a: 'zero-WebView',
      title2b: 'file manager',
      subtitle1: 'Go and native GPU rendering. No browser engine.',
      subtitle2:
        'A built-in image viewer, text editor, Markdown preview and offline OCR on macOS.',
      downloadWindows: 'Download for Windows',
      downloadMacos: 'Download for macOS',
      linux: 'Linux',
      size: 'Under 10 MB',
      platforms: 'macOS 13+ / Windows 10+ / 64-bit Linux',
      free: 'Free & open source',
      noscriptBefore: 'JavaScript is disabled. You can download the installer from',
      noscriptLink: 'GitHub Releases',
      noscriptAfter: '.',
      screenshotAlt: 'ZFM list view with sidebar, tabs and file list',
    },
    features: {
      title: 'Native, minimal, and easier to live with',
      intro:
        'You open a file manager more than almost anything else on your computer. ZFM keeps the interface quiet and the common actions within reach.',
      cards: [
        {
          icon: 'device-desktop',
          title: 'Native',
          body: 'Go and MyGo draw the UI through Metal and Direct3D, so scrolling, selecting and dragging feel native.',
        },
        {
          icon: 'hand-click',
          title: 'Minimal',
          body: 'Common actions are visible at a glance. No nested menus, almost nothing to learn.',
        },
        {
          icon: 'photo',
          title: 'Image viewer',
          body: 'Double-click or press Space to preview, scroll to switch images, check dimensions and file info, and delete right there.',
        },
        {
          icon: 'file-text',
          title: 'Text editor',
          body: 'Press Space or use the right-click menu to edit text with live Markdown preview.',
        },
        {
          icon: 'music',
          title: 'Mini music player',
          body: 'A built-in mini player: hover an audio file and press Space to start playing.',
        },
        {
          icon: 'text-recognition',
          title: 'OCR (macOS only)',
          body: 'Uses the system Vision framework to read text from screenshots and scans offline. Images never leave your Mac.',
        },
        {
          icon: 'file-zip',
          title: 'Archive preview',
          body: 'Press Space to browse zip, tar and tar.gz archives, extract just the files you need, or unpack the whole thing.',
        },
        {
          icon: 'layout-columns',
          title: 'Split view',
          body: 'Browse two folders side by side in one tab: drag files across to move them, hold Option to copy.',
        },
        {
          icon: 'star',
          title: 'Bookmarks',
          body: 'Right-click a folder to pin it to the sidebar, open it in one click, and give it your own color and order.',
        },
      ],
      more: 'Also: tabs · drag and drop · search and filter · Finder takeover (macOS) · dark and light themes',
    },
    screens: {
      blocks: [
        {
          title: 'List or grid — whatever fits',
          body: 'Use the detailed list for sorting files and the grid for images and design work. Thumbnails are generated and cached in the background, so large folders stay responsive.',
          bullets: [
            'Dark and light themes that follow the system',
            'File-type badges and native icons',
            'Keyboard, mouse and trackpad all feel right',
          ],
          alt: 'ZFM grid view with image thumbnails',
        },
        {
          title: 'Split view, side by side',
          body: "Compare two folders while you copy, move and inspect them. Each pane keeps its own history and selection, so you don't have to jump between tabs.",
          bullets: [
            'Switch between one pane and two with one click',
            'Middle-click or Ctrl-click to open a folder in a new tab',
            'Drag files out to other apps, or drop them in',
          ],
          alt: 'ZFM split view showing two folders',
        },
        {
          title: 'Edit a line without opening another app',
          body: 'The built-in editor handles search, line-wrap and encoding display, and Markdown previews live. Fix a config or jot a note without leaving ZFM.',
          bullets: [
            'Live Markdown preview with working code blocks and tables',
            'Quick close, save and undo',
            'Large files open read-only, so nothing changes by accident',
          ],
          alt: 'ZFM built-in text editor with Markdown preview',
        },
        {
          title: 'View images, and lift the text out',
          body: 'Double-click an image to preview it, scroll or use the arrow keys to move between images, and check dimensions and file info. On macOS, the system Vision framework can pull text from screenshots and scans so you can copy it.',
          bullets: [
            'Common image formats, with EXIF orientation respected',
            'Delete images right from the viewer',
            'Recognition runs offline; images never leave your computer',
          ],
          alt: 'ZFM image viewer with macOS OCR',
        },
      ],
      ocrNote: 'OCR · macOS only',
    },
    faq: {
      title: 'Frequently asked questions',
      items: [
        {
          q: 'Is ZFM free?',
          a: 'Yes. ZFM is open source under AGPL-3.0. There is no subscription, no in-app purchase, and no feature gating.',
        },
        {
          q: 'Which platforms are supported?',
          a: 'macOS 13 Ventura or later (Apple silicon and Intel), 64-bit Windows 10 and 11, and 64-bit Linux (glibc distributions with GTK 3).',
        },
        {
          q: 'macOS says the developer cannot be verified. What should I do?',
          a: 'The current build is not signed or notarized by Apple, so Gatekeeper blocks it on first launch. In Applications, right-click ZFM and choose Open, then confirm. You can also allow it in System Settings → Privacy & Security. If macOS says the app is damaged, confirm the installer came from the official Releases and run sudo xattr -dr com.apple.quarantine /Applications/ZFM.app in Terminal.',
        },
        {
          q: 'Windows says it protected my PC. What should I do?',
          a: "Click More info → Run anyway. This is SmartScreen's standard warning for unsigned installers and does not affect how ZFM works.",
        },
        {
          q: 'Why does "zero webview" matter?',
          a: 'Many desktop apps ship an entire Chromium build inside. ZFM renders its interface directly on the GPU, with no browser engine: faster startup and a much smaller attack surface.',
        },
        {
          q: 'Which archive formats are supported?',
          a: 'Preview and extraction support zip, tar, tar.gz (.tgz), tar.bz2, tar.xz and single .gz files; .7z, .rar and encrypted archives are not supported yet. Above 256 MB for .tar.gz / .tar.bz2 and 64 MB for .tar.xz, ZFM skips the file list but still extracts the archive.',
        },
        {
          q: 'Why is OCR macOS-only?',
          a: "OCR uses Apple's Vision framework, which runs fully offline with no model download. Windows has no equally good system-level text recognition, and we won't add hundreds of megabytes of models for one feature.",
        },
        {
          q: 'Does ZFM read or upload my files?',
          a: 'No. Files are processed on your computer, and OCR runs locally. The app only sends optional anonymous usage stats (version, OS, architecture), with no file names, paths or contents.',
        },
        {
          q: 'How do I update?',
          a: 'Choose Check for Updates from the More menu at the bottom left of the window, or download the latest version and install it over the old one. On macOS you can also use the ZFM menu in the menu bar. For the Windows portable build, just unzip the new version.',
        },
        {
          q: 'Can ZFM be my default folder opener?',
          a: 'Yes. On macOS, enable Finder takeover under Settings → System Integration. Other apps will then open folders in ZFM. It asks for confirmation the first time and can be turned off at any time.',
        },
      ],
      moreBefore: 'Still have questions? Ask on ',
      issues: 'GitHub Issues',
      moreMiddle: ', or read the ',
      changelog: 'changelog',
      moreAfter: '.',
    },
    cta: {
      title: 'A file manager that gets out of the way',
      body: 'Free and open source. Under 10 MB, with no Electron or WebView runtime, and nothing left running in the background.',
      downloadLinux: 'Download for Linux',
      github: 'View the source on GitHub · AGPL-3.0',
    },
    structured: {
      os: 'macOS 13+, Windows 10+, Linux x64',
    },
  },

  dialog: {
    title: 'Download ZFM',
    close: 'Close download dialog',
    tabsLabel: 'Choose a platform',
    latest: (version) => `Latest version v${version}`,
    platformNotes: {
      windows: 'For 64-bit Windows 10 and 11',
      macos: 'For macOS 13 Ventura or later',
    },
    options: {
      'windows-setup': { label: 'Installer', detail: '.exe' },
      'windows-portable': { label: 'Portable', detail: '.zip · No install, no registry' },
      'macos-arm64': { label: 'Apple silicon', detail: '.dmg · M-series' },
      'macos-x64': { label: 'Intel', detail: '.dmg · x86_64' },
      'linux-deb-amd64': { label: 'Debian / Ubuntu', detail: '.deb · x86_64' },
      'linux-rpm-x64': { label: 'Fedora / RHEL', detail: '.rpm · x86_64' },
      'linux-tar-amd64': { label: 'Universal tarball', detail: '.tar.gz · x86_64' },
    },
    recommended: 'Recommended',
    download: 'Download',
    allVersions: 'All releases',
    freeOpenSource: 'Free & open source · AGPL-3.0',
    fallback: 'Go to GitHub Releases',
    windowsHint:
      'If Windows says it protected your PC, click More info → Run anyway. The installer and portable build are identical in features; the portable one runs straight from the unzipped folder.',
    macosHint:
      'This build is not signed or notarized by Apple. On first launch, right-click ZFM in Applications and choose Open, or allow it under System Settings → Privacy & Security. If macOS says the app is damaged, confirm the installer came from the official Releases and run this in Terminal:',
    macosCommand: 'sudo xattr -dr com.apple.quarantine /Applications/ZFM.app',
    linuxHint:
      'For 64-bit glibc distributions (Debian, Ubuntu, Fedora, Arch, …); GTK 3 is required. You can also install the deb or rpm directly with apt install ./… or dnf install ./…, or use the one-line installer below:',
    linuxCommand:
      'curl -fsSL https://github.com/helloxz/zfm/releases/latest/download/install.sh | sh',
  },

  changelogPage: {
    metaTitle: 'Changelog · ZFM',
    metaDescription:
      'Release notes for the latest 10 versions of ZFM: new features, improvements and fixes.',
    title: 'Changelog',
    introBefore: (count) => `Showing the latest ${count} released versions. Older entries are in `,
    introLink: 'GitHub Releases',
    introAfter: '.',
    latest: 'Latest',
    viewOnGithub: 'View this release on GitHub',
    ctaTitle: 'Don’t have ZFM yet?',
    download: 'Download the latest version',
    source: 'View the source on GitHub',
  },

  privacyPage: {
    metaTitle: 'Privacy Policy · ZFM',
    metaDescription:
      'ZFM privacy policy: files are processed locally, anonymous usage stats are opt-out, and this website only uses its own analytics.',
    title: 'Privacy Policy',
    updatedLabel: 'Last updated',
    updatedDate: '2026-12-13',
    intro:
      'ZFM is a local-first desktop file manager. This policy covers two things: how the app handles data, and how this website handles visits.',
    summaryTitle: 'In short',
    summary: [
      'Your files stay on your computer by default and are never uploaded unless you explicitly configure and trigger image hosting upload.',
      'Anonymous usage stats are on by default and can be turned off in Settings → Privacy.',
      'This website uses aggregate analytics only — never for ads or cross-site tracking.',
    ],
    sections: [
      {
        title: '1. Data the app handles',
        html: `<h3>Files and paths</h3>
<p>ZFM reads the folders you are browsing on your own machine to show entries, thumbnails and file details. File names, paths and contents are never sent to a server unless you explicitly trigger an image hosting upload.</p>
<h3>Local settings</h3>
<p>Theme, language, view mode, sort order, the hidden-file toggle, split state and privacy settings are stored in a local config file so they can be restored on the next launch. If you enable the optional ImgURL integration, your API token and upload preferences are stored in plaintext in a separate local file (<code>imgurl.json</code>, readable only by your user account). You can find and delete them in the system's app data directory.</p>
<h3>Cache</h3>
<p>Thumbnails and some previews are cached locally to speed up repeat browsing. You can delete the cache at any time; it rebuilds automatically.</p>
<h3>Local logs</h3>
<p>ZFM records errors and a summary of the copy, move and delete actions you perform (paths, counts and error text) on your own machine, to help troubleshoot problems. Logs stay local, never include file contents and are never uploaded; you can view and clear them from the Action Log item in the More menu at the bottom-left.</p>
<h3>Clipboard and file operations</h3>
<p>ZFM reads or writes the clipboard and the affected files only when you copy, cut, paste or drag them yourself.</p>`,
      },
      {
        title: '2. Anonymous usage stats',
        html: `<p>To estimate installs, active devices and version distribution, ZFM sends a small anonymous payload. It is on by default and can be switched off at any time in Settings → Privacy → Anonymous usage stats; after that, nothing is sent.</p>`,
      },
      {
        title: '3. Other network access',
        html: `<ul>
<li><strong>Update checks</strong>: when you check for updates, the app contacts GitHub Releases for version information.</li>
<li><strong>Text recognition (OCR)</strong>: macOS only, using the built-in Vision framework locally. Images never leave your computer.</li>
<li><strong>Image hosting upload (ImgURL, off by default)</strong>: only when you explicitly enter a token in Image Hosting settings to fetch albums or right-click a supported image to upload does ZFM send API requests and the selected image to <code>imgurl.org</code>, subject to ImgURL's terms and privacy policy.</li>
<li>Beyond these, ZFM does not make network requests.</li>
</ul>`,
      },
      {
        title: '4. This website',
        html: `<ul>
<li>This site uses its own analytics to understand page views. It is not used for advertising and does not track you across sites.</li>
<li>This site does not use cookies for ad tracking. Your theme preference is stored in localStorage only to remember your choice.</li>
<li>No third-party fonts are loaded. Apart from the analytics script above, no other third-party scripts are included.</li>
<li>The site is hosted on Cloudflare Pages. As an infrastructure provider, Cloudflare may keep basic access logs (IP, user agent, time) for security and traffic statistics, under Cloudflare's privacy policy.</li>
<li>Download links point to GitHub Releases; downloading is subject to GitHub's privacy statement.</li>
</ul>`,
      },
      {
        title: '5. Changes and contact',
        html: `<p>If this policy changes, we will update the date at the top of this page. Questions about the policy can be posted in <a href="https://github.com/helloxz/zfm/issues" target="_blank" rel="noopener nofollow">GitHub Issues</a>.</p>`,
      },
    ],
  },
};
