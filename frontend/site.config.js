export default {
  site: {
    title: "MyPicture",
    url: "https://img.js.gripe",
    tagline: "图片上传",
    description: "轻量图片上传与链接生成。",
    language: "zh-CN",
    author: "MyPicture",
    logo: "/favicon.ico",
    brandMark: "M",
    footer: "",
    stylesheets: [{ href: "/upload.css", routes: ["/"] }],
    clientModules: [{ src: "/upload.js", routes: ["/"] }]
  },
  navigation: [],
  theme: {
    name: "default",
    tokens: {
      "--ep-color-brand": "#a75b39",
      "--ep-color-brand-hover": "#81452d",
      "--ep-color-accent": "#c17b4d",
      "--ep-color-canvas": "#f5f0e7",
      "--ep-color-surface": "#fffefa",
      "--ep-color-surface-muted": "#ece5da",
      "--ep-color-text": "#302923",
      "--ep-color-muted": "#6a6860",
      "--ep-color-border": "#dfd8cc",
      "--ep-color-focus": "#265d91",
      "--ep-content-width": "1240px",
      "--ep-prose-width": "1240px",
      "--ep-radius-sm": "5px",
      "--ep-radius-md": "9px",
      "--ep-radius-lg": "14px"
    }
  },
  designSystem: { stylesheets: ["bootstrap"] },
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
  server: { host: "127.0.0.1", port: 8998 },
  editor: { host: "127.0.0.1", port: 8819 },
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
