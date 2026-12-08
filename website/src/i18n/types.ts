import type { IconName } from '../lib/icons';

export type Lang = 'zh' | 'en';

export type DownloadOptionId =
  | 'windows-setup'
  | 'windows-portable'
  | 'macos-arm64'
  | 'macos-x64'
  | 'linux-deb-amd64'
  | 'linux-rpm-x64'
  | 'linux-tar-amd64';

export type FeatureCard = {
  icon: IconName;
  title: string;
  body: string;
};

export type ScreenBlock = {
  title: string;
  body: string;
  bullets: string[];
  alt: string;
};

export type FaqItem = {
  q: string;
  a: string;
};

export type HomeCopy = {
  metaTitle: string;
  metaDescription: string;
  hero: {
    title1: string;
    title2a: string;
    title2b: string;
    subtitle1: string;
    subtitle2: string;
    downloadWindows: string;
    downloadMacos: string;
    linux: string;
    size: string;
    platforms: string;
    free: string;
    noscriptBefore: string;
    noscriptLink: string;
    noscriptAfter: string;
    screenshotAlt: string;
  };
  features: {
    title: string;
    intro: string;
    cards: FeatureCard[];
    more: string;
  };
  screens: {
    blocks: ScreenBlock[];
    ocrNote: string;
  };
  faq: {
    title: string;
    items: FaqItem[];
    moreBefore: string;
    issues: string;
    moreMiddle: string;
    changelog: string;
    moreAfter: string;
  };
  cta: {
    title: string;
    body: string;
    downloadLinux: string;
    github: string;
  };
  structured: {
    os: string;
  };
};

export type DialogCopy = {
  title: string;
  close: string;
  tabsLabel: string;
  latest: (version: string) => string;
  platformNotes: Record<'windows' | 'macos', string>;
  options: Record<DownloadOptionId, { label: string; detail: string }>;
  recommended: string;
  download: string;
  allVersions: string;
  freeOpenSource: string;
  fallback: string;
  windowsHint: string;
  macosHint: string;
  macosCommand: string;
  linuxHint: string;
  linuxCommand: string;
};

export type ChangelogCopy = {
  metaTitle: string;
  metaDescription: string;
  title: string;
  introBefore: (count: number) => string;
  introLink: string;
  introAfter: string;
  latest: string;
  viewOnGithub: string;
  ctaTitle: string;
  download: string;
  source: string;
};

export type PrivacyCopy = {
  metaTitle: string;
  metaDescription: string;
  title: string;
  updatedLabel: string;
  updatedDate: string;
  intro: string;
  summaryTitle: string;
  summary: string[];
  sections: { title: string; html: string }[];
};

export type NavCopy = {
  features: string;
  screenshots: string;
  changelog: string;
  privacy: string;
  github: string;
  themeToLight: string;
  themeToDark: string;
  languageLabel: string;
  languageAria: string;
};

export type FooterCopy = {
  tagline: string;
  product: string;
  resources: string;
  download: string;
  changelog: string;
  privacy: string;
  github: string;
  issues: string;
  license: string;
  licenseLine: string;
};

export type Copy = {
  htmlLang: string;
  ogLocale: string;
  skipToContent: string;
  nav: NavCopy;
  footer: FooterCopy;
  home: HomeCopy;
  dialog: DialogCopy;
  changelogPage: ChangelogCopy;
  privacyPage: PrivacyCopy;
};
