/**
 * 官网更新日志：构建时解析仓库根目录的 `CHANGELOG.md`，只展示不超过当前
 * `mygo.json` 版本的最近 10 个已发布版本。英文页面沿用同一份中文条目。
 */
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import type { Lang } from '../i18n/types';
import { RELEASE } from './release';

export type ChangeKind = 'added' | 'improved' | 'fixed' | 'changed';

export const CHANGE_LABELS: Record<Lang, Record<ChangeKind, string>> = {
  zh: { added: '新增', improved: '优化', fixed: '修复', changed: '调整' },
  en: { added: 'Added', improved: 'Improved', fixed: 'Fixed', changed: 'Changed' },
};

export type ChangelogChange = {
  kind?: ChangeKind;
  text: string;
};

export type ChangelogNote = {
  version: string;
  url: string;
  changes: ChangelogChange[];
};

const REPO = 'helloxz/zfm';
const MAX_NOTES = 10;

/** CHANGELOG 条目前缀 → 页面标签。未识别的前缀保留完整文案、不显示标签。 */
const PREFIX_KIND: Record<string, ChangeKind> = {
  新增: 'added',
  优化: 'improved',
  修复: 'fixed',
  调整: 'changed',
  变更: 'changed',
  升级: 'changed',
};

function readChangelog(): string | null {
  const candidates = [join(process.cwd(), '..', 'CHANGELOG.md'), join(process.cwd(), 'CHANGELOG.md')];
  for (const file of candidates) {
    try {
      return readFileSync(file, 'utf8');
    } catch {
      // 换下一个候选路径
    }
  }
  return null;
}

type Section = { version: string; bullets: string[] };

function splitSections(markdown: string): Section[] {
  const sections: Section[] = [];
  let current: Section | null = null;

  for (const raw of markdown.split(/\r?\n/)) {
    const line = raw.trimEnd();
    const heading = line.match(/^##\s+(.+?)\s*$/);
    if (heading) {
      if (current) sections.push(current);
      current = { version: heading[1].replace(/^v/i, '').trim(), bullets: [] };
      continue;
    }
    if (!current) continue;

    const bullet = line.match(/^\s*[-*]\s+(.+)$/);
    if (bullet) {
      current.bullets.push(bullet[1].trim());
    } else if (line.trim() && current.bullets.length > 0) {
      // 手工换行的条目：拼回上一条
      current.bullets[current.bullets.length - 1] += ` ${line.trim()}`;
    }
  }
  if (current) sections.push(current);
  return sections;
}

function parseChange(raw: string): ChangelogChange {
  const match = raw.match(/^([^：:]{1,6})[：:]\s*(.+)$/);
  if (match) {
    const kind = PREFIX_KIND[match[1].trim()];
    if (kind) return { kind, text: match[2].trim() };
  }
  return { text: raw };
}

function versionParts(version: string): number[] | null {
  const match = version.match(/^v?(\d+)\.(\d+)\.(\d+)$/i);
  if (!match) return null;
  return [Number(match[1]), Number(match[2]), Number(match[3])];
}

function compareVersion(a: string, b: string): number {
  const left = versionParts(a);
  const right = versionParts(b);
  if (!left || !right) return 0;
  for (let i = 0; i < 3; i += 1) {
    if (left[i] !== right[i]) return left[i] - right[i];
  }
  return 0;
}

function parse(markdown: string): ChangelogNote[] {
  return splitSections(markdown)
    .filter((section) => versionParts(section.version) !== null)
    // 过滤掉 CHANGELOG 里已经写好、但尚未发版的版本
    .filter((section) => compareVersion(section.version, RELEASE.version) <= 0)
    .slice(0, MAX_NOTES)
    .map((section) => ({
      version: section.version,
      url: `https://github.com/${REPO}/releases/tag/v${section.version}`,
      changes: section.bullets.map(parseChange),
    }));
}

const markdown = readChangelog();
if (markdown === null) {
  console.warn('[changelog] 未找到根目录 CHANGELOG.md，更新日志将为空');
}

export const CHANGELOG: ChangelogNote[] = markdown ? parse(markdown) : [];
