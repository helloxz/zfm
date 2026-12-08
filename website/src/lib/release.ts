/**
 * 下载信息：版本号来自仓库根目录的 `mygo.json`，下载地址按发布产物的固定命名规则拼接，
 * 不请求 GitHub API，也不依赖任何 CI 配置。
 *
 * 命名契约（与 .github/workflows/release.yml 的产物保持一致）：
 *   macOS Apple 芯片  zfm-<version>-arm64.dmg
 *   macOS Intel       zfm-<version>-amd64.dmg
 *   Windows 安装包    zfm-setup-<version>-amd64.exe
 *   Windows 便携版    zfm-<version>-windows-amd64-portable.zip
 *   Linux Debian      zfm_<version>_amd64.deb
 *   Linux RPM         zfm-<version>-1.x86_64.rpm
 *   Linux 压缩包      zfm-<version>-linux-amd64.tar.gz
 * 修改产物命名时必须同步修改这里，否则下载链接会 404。
 */
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import type { DownloadOptionId } from '../i18n/types';

const REPO = 'helloxz/zfm';
const DOWNLOAD_BASE = `https://github.com/${REPO}/releases/download`;

export type PlatformId = 'windows' | 'macos' | 'linux';

export type DownloadOption = {
  id: DownloadOptionId;
  url: string;
  recommended?: boolean;
};

export type ReleaseInfo = {
  version: string;
  tag: string;
  downloads: Record<PlatformId, DownloadOption[]>;
};

/**
 * 读取 mygo.json 的版本号。
 *
 * 构建时 cwd 是 `website/`，因此先找 `../mygo.json`；同时兼容直接在仓库根目录运行构建。
 */
function readVersion(): string {
  const candidates = [join(process.cwd(), '..', 'mygo.json'), join(process.cwd(), 'mygo.json')];

  for (const file of candidates) {
    try {
      const parsed: unknown = JSON.parse(readFileSync(file, 'utf8'));
      if (parsed && typeof parsed === 'object') {
        const version = (parsed as { version?: unknown }).version;
        if (typeof version === 'string' && version.trim()) return version.trim().replace(/^v/, '');
      }
    } catch {
      // 换下一个候选路径
    }
  }

  throw new Error('[release] 无法读取 mygo.json 的版本号，请确认构建目录为 website/');
}

const version = readVersion();
const tag = `v${version}`;
const asset = (name: string) => `${DOWNLOAD_BASE}/${tag}/${name}`;

export const RELEASE: ReleaseInfo = {
  version,
  tag,
  downloads: {
    windows: [
      {
        id: 'windows-setup',
        url: asset(`zfm-setup-${version}-amd64.exe`),
        recommended: true,
      },
      {
        id: 'windows-portable',
        url: asset(`zfm-${version}-windows-amd64-portable.zip`),
      },
    ],
    macos: [
      {
        id: 'macos-arm64',
        url: asset(`zfm-${version}-arm64.dmg`),
        recommended: true,
      },
      {
        id: 'macos-x64',
        url: asset(`zfm-${version}-amd64.dmg`),
      },
    ],
    linux: [
      {
        id: 'linux-deb-amd64',
        url: asset(`zfm_${version}_amd64.deb`),
        recommended: true,
      },
      {
        id: 'linux-rpm-x64',
        url: asset(`zfm-${version}-1.x86_64.rpm`),
      },
      {
        id: 'linux-tar-amd64',
        url: asset(`zfm-${version}-linux-amd64.tar.gz`),
      },
    ],
  },
};
