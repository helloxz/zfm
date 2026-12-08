// @ts-check
import { defineConfig } from 'astro/config';
import sitemap from '@astrojs/sitemap';
import tailwindcss from '@tailwindcss/vite';

// 官网为纯静态站点（Cloudflare Pages）：`pnpm build` 输出到 website/dist。
// Tailwind CSS v4 通过官方 Vite 插件接入，样式入口见 src/styles/global.css。
export default defineConfig({
  site: 'https://zfm.xphub.dev',
  output: 'static',
  trailingSlash: 'ignore',
  integrations: [sitemap()],
  vite: {
    plugins: [tailwindcss()],
  },
  build: {
    inlineStylesheets: 'auto',
  },
});
