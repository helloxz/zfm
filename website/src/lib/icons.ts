/**
 * 站点图标统一取自 Tabler Icons（MIT）官方 SVG，与应用内图标规范保持一致。
 * 通过 Vite 的 `?raw` 内联进 HTML，避免额外请求。
 */
import bolt from '../icons/bolt.svg?raw';
import brandApple from '../icons/brand-apple.svg?raw';
import brandGithub from '../icons/brand-github.svg?raw';
import brandUbuntu from '../icons/brand-ubuntu.svg?raw';
import brandWindows from '../icons/brand-windows.svg?raw';
import check from '../icons/check.svg?raw';
import chevronDown from '../icons/chevron-down.svg?raw';
import deviceDesktop from '../icons/device-desktop.svg?raw';
import download from '../icons/download.svg?raw';
import externalLink from '../icons/external-link.svg?raw';
import fileText from '../icons/file-text.svg?raw';
import fileZip from '../icons/file-zip.svg?raw';
import gridDots from '../icons/grid-dots.svg?raw';
import handClick from '../icons/hand-click.svg?raw';
import layoutColumns from '../icons/layout-columns.svg?raw';
import list from '../icons/list.svg?raw';
import moon from '../icons/moon.svg?raw';
import music from '../icons/music.svg?raw';
import photo from '../icons/photo.svg?raw';
import shieldLock from '../icons/shield-lock.svg?raw';
import star from '../icons/star.svg?raw';
import sun from '../icons/sun.svg?raw';
import textRecognition from '../icons/text-recognition.svg?raw';
import x from '../icons/x.svg?raw';

export const ICONS = {
  bolt,
  'brand-apple': brandApple,
  'brand-github': brandGithub,
  'brand-ubuntu': brandUbuntu,
  'brand-windows': brandWindows,
  check,
  'chevron-down': chevronDown,
  'device-desktop': deviceDesktop,
  download,
  'external-link': externalLink,
  'file-text': fileText,
  'file-zip': fileZip,
  'grid-dots': gridDots,
  'hand-click': handClick,
  'layout-columns': layoutColumns,
  list,
  moon,
  music,
  photo,
  'shield-lock': shieldLock,
  star,
  sun,
  'text-recognition': textRecognition,
  x,
} as const;

export type IconName = keyof typeof ICONS;
