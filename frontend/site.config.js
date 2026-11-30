export default {
  site: {
    title: "MyPicture",
    tagline: "图片上传与预览",
    description: "轻量的图片上传与链接预览工具。",
    language: "zh-CN",
    author: "MyPicture",
    footer: "图片上传与预览",
    stylesheets: [{ href: "/upload.css", routes: ["/"] }],
    clientModules: [{ src: "/upload.js", routes: ["/"] }]
  },
  navigation: [],
  theme: {
    name: "default",
    tokens: {
      "--ep-color-brand": "#7a4e36",
      "--ep-color-brand-hover": "#5e3a28",
      "--ep-color-accent": "#b16a43",
      "--ep-color-canvas": "#f4f0e9",
      "--ep-color-surface": "#fffefa",
      "--ep-color-surface-muted": "#ece5da",
      "--ep-color-text": "#292824",
      "--ep-color-muted": "#6a6860",
      "--ep-color-border": "#dfd8cc",
      "--ep-color-focus": "#265d91",
      "--ep-content-width": "940px",
      "--ep-prose-width": "680px",
      "--ep-radius-sm": "5px",
      "--ep-radius-md": "9px",
      "--ep-radius-lg": "14px"
    }
  },
  build: {
    contentDir: "content",
    themesDir: "node_modules/edgepress/themes",
    staticDir: "static",
    assetsDir: "content/assets",
    outputDir: "dist",
    cacheDir: ".edgepress-cache",
    incremental: true,
    minifyCss: true
  },
  server: { host: "127.0.0.1", port: 8997 },
  editor: { host: "127.0.0.1", port: 8818 },
  plugins: {
    search: { enabled: false },
    consent: { enabled: false, showBanner: false, version: 1, expiryDays: 180, services: [] },
    toc: { enabled: false },
    dataSaver: { enabled: false }
  },
  privacy: {
    consent: { enabled: false, showBanner: false, version: 1, expiryDays: 180, services: [] }
  }
};
