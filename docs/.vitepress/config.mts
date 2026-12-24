import { defineConfig } from 'vitepress'

const intro = [
  { text: '项目与运行模式', link: '/overview' },
  { text: '系统架构与目录', link: '/architecture' }
]
const guides = [
  { text: '管理员指南', link: '/admin' },
  { text: '供应商托售指南', link: '/supplier' },
  { text: '买家调用指南', link: '/buyer' }
]
export default defineConfig({
  lang: 'zh-CN',
  title: 'TokenShop',
  description: 'AI 账号额度托售与模型调用指南',
  base: '/TokenShop/',
  themeConfig: {
    nav: [intro[0], intro[1], { text: '使用指南', items: guides }],
    sidebar: [{ text: '了解 TokenShop', items: intro }, { text: '使用指南', items: guides }],
    socialLinks: [{ icon: 'github', link: 'https://github.com/cnmbdb/TokenShop' }],
    search: { provider: 'local' },
    outline: { label: '本页目录' },
    docFooter: { prev: '上一页', next: '下一页' },
    sidebarMenuLabel: '菜单', returnToTopLabel: '回到顶部'
  }
})
