import type { Lang } from '../i18n/types';

/** 统一按北京时间展示版本发布日期。 */
export function formatDate(value: string, lang: Lang = 'zh'): string {
  if (!value) return '';
  const input = value.length === 10 ? `${value}T00:00:00+08:00` : value;
  const date = new Date(input);
  if (Number.isNaN(date.getTime())) return '';
  return new Intl.DateTimeFormat(lang === 'en' ? 'en-US' : 'zh-CN', {
    timeZone: 'Asia/Shanghai',
    year: 'numeric',
    month: 'long',
    day: 'numeric',
  }).format(date);
}
