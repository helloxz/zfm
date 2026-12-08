import { en } from './en';
import { zh } from './zh';
import type { Copy, Lang } from './types';

export function getCopy(lang: Lang): Copy {
  return lang === 'en' ? en : zh;
}

export type { Copy, Lang };
