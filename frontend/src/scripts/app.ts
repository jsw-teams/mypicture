type Bootstrap = {
  ok: boolean;
  initialized: boolean;
  setup_url: string;
  lang: string;
  site: {
    site_name: string;
    site_description: string;
    seo_title: string;
    seo_description: string;
    upload_max_bytes: number;
    allowed_mimes: string[];
  };
  captcha: {
    enabled: boolean;
    provider: string;
    site_key: string;
  };
};

type BatchImage = {
  id: string;
  name: string;
  url: string;
  mime_type: string;
  size_bytes: number;
  width: number;
  height: number;
};

const root = document.querySelector<HTMLElement>('[data-app]');
const userLang = (navigator.language || '').toLowerCase().startsWith('en') ? 'en' : 'zh';
document.documentElement.lang = userLang === 'en' ? 'en' : 'zh-CN';

const dict = {
  zh: {
    brand: 'pic.js.gripe',
    ready: 'READY', uploadTitle: '上传图片', chooseImages: '选择图片', clear: '清空', startUpload: '开始上传', dropStrong: '拖拽图片到这里，或点击选择', dropHelp: '支持多图上传，完成后自动生成分享地址。',
    loginTitle: '管理员登录', username: '用户名', password: '密码', loginSubmit: '进入后台',
    dashboard: '仪表盘', images: '图片', siteSettings: '站点', captcha: '验证', telegram: 'Telegram', cdn: 'CDN', account: '账号', logout: '退出',
    notFoundTitle: '页面不存在', notFoundCopy: '这个地址没有可用内容。', backHome: '返回首页',
    adminTitle: '后台管理', imageTitle: '图片管理', siteTitle: '站点设置', captchaTitle: '人机验证', telegramTitle: 'Telegram 通道', cdnTitle: 'CDN 缓存', accountTitle: '账号安全',
    totalImages: '图片总数', recentImages: '最近图片', auditLogs: '审计日志', save: '保存', filter: '筛选', search: '按文件名、ID、哈希搜索', noImages: '暂无图片', noLogs: '暂无日志',
    filename: '文件', policy: '策略', status: '状态', createdAt: '创建时间', edit: '编辑', normal: '正常',
  },
  en: {
    brand: 'pic.js.gripe',
    ready: 'READY', uploadTitle: 'Upload images', chooseImages: 'Choose images', clear: 'Clear', startUpload: 'Start upload', dropStrong: 'Drop images here, or click to choose', dropHelp: 'Multiple images are supported. Share links are generated after upload.',
    loginTitle: 'Admin login', username: 'Username', password: 'Password', loginSubmit: 'Enter admin',
    dashboard: 'Dashboard', images: 'Images', siteSettings: 'Site', captcha: 'Captcha', telegram: 'Telegram', cdn: 'CDN', account: 'Account', logout: 'Logout',
    notFoundTitle: 'Page not found', notFoundCopy: 'Nothing is available at this address.', backHome: 'Back home',
    adminTitle: 'Admin Console', imageTitle: 'Images', siteTitle: 'Site Settings', captchaTitle: 'Captcha', telegramTitle: 'Telegram Channel', cdnTitle: 'CDN Cache', accountTitle: 'Account Security',
    totalImages: 'Total images', recentImages: 'Recent images', auditLogs: 'Audit logs', save: 'Save', filter: 'Filter', search: 'Search filename, ID, or hash', noImages: 'No images', noLogs: 'No logs',
    filename: 'File', policy: 'Policy', status: 'Status', createdAt: 'Created', edit: 'Edit', normal: 'Normal',
  },
} as const;

const t = (key: keyof typeof dict.zh) => dict[userLang][key] || dict.zh[key];
document.querySelectorAll<HTMLElement>('[data-i18n]').forEach((node) => {
  const key = node.dataset.i18n as keyof typeof dict.zh;
  if (key && t(key)) node.textContent = t(key);
});

const escapeHTML = (value: string) => {
  const div = document.createElement('div');
  div.textContent = value || '';
  return div.innerHTML;
};

const humanSize = (size: number) => {
  const units = ['B', 'KB', 'MB', 'GB'];
  let value = size;
  let index = 0;
  while (value >= 1024 && index < units.length - 1) {
    value /= 1024;
    index += 1;
  }
  return `${value.toFixed(value < 10 && index > 0 ? 1 : 0)} ${units[index]}`;
};

const getJSON = async <T>(url: string): Promise<T> => {
  const response = await fetch(url, { headers: { Accept: 'application/json' } });
  const data = await response.json();
  if (!response.ok) throw new Error(data?.error || `Request failed: ${response.status}`);
  return data as T;
};

if (root?.dataset.page === 'upload') {
  const filesInput = document.getElementById('files-input') as HTMLInputElement;
  const pickBtn = document.getElementById('pick-btn') as HTMLButtonElement;
  const clearBtn = document.getElementById('clear-btn') as HTMLButtonElement;
  const uploadBtn = document.getElementById('upload-btn') as HTMLButtonElement;
  const dropZone = document.getElementById('drop-zone') as HTMLLabelElement;
  const fileList = document.getElementById('file-list') as HTMLElement;
  const uploadError = document.getElementById('upload-error') as HTMLElement;
  const progressWrap = document.getElementById('progress-wrap') as HTMLElement;
  const progressBar = document.getElementById('progress-bar') as HTMLSpanElement;
  const uploadPanel = document.getElementById('upload-panel') as HTMLElement;
  const resultPanel = document.getElementById('result-panel') as HTMLElement;
  const resultList = document.getElementById('result-list') as HTMLElement;
  const confirmPanel = document.getElementById('confirm-panel') as HTMLElement;
  const confirmCopy = document.getElementById('confirm-copy') as HTMLElement;
  const confirmBtn = document.getElementById('confirm-btn') as HTMLButtonElement;
  const captchaModal = document.getElementById('captcha-modal') as HTMLElement;
  const captchaClose = document.getElementById('captcha-close') as HTMLButtonElement;
  const captchaContainer = document.getElementById('captcha-container') as HTMLElement;

  let selectedFiles: File[] = [];
  let bootstrap: Bootstrap | null = null;
  let captchaToken = '';
  let captchaWidgetId: unknown = null;
  let captchaLoaded = false;
  let pendingUpload = false;

  const showOnly = (panel: 'upload' | 'result' | 'confirm') => {
    uploadPanel.classList.toggle('hidden', panel !== 'upload');
    resultPanel.classList.toggle('hidden', panel !== 'result');
    confirmPanel.classList.toggle('hidden', panel !== 'confirm');
  };

  const showError = (message: string) => {
    uploadError.textContent = message;
    uploadError.classList.remove('hidden');
  };

  const clearError = () => {
    uploadError.textContent = '';
    uploadError.classList.add('hidden');
  };

  const setProgress = (percent: number) => {
    progressWrap.classList.remove('hidden');
    progressBar.style.width = `${Math.max(0, Math.min(100, Math.round(percent)))}%`;
  };

  const renderFiles = () => {
    if (!selectedFiles.length) {
      fileList.className = 'file-list empty';
      fileList.textContent = '尚未选择文件。';
      return;
    }
    fileList.className = 'file-list';
    fileList.innerHTML = selectedFiles.map((file, index) => `
      <div class="file-item">
        <div class="file-meta">
          <strong>${escapeHTML(file.name)}</strong>
          <div class="meta-line">${humanSize(file.size)} / ${escapeHTML(file.type || 'unknown')}</div>
        </div>
        <button class="remove-btn" type="button" data-remove="${index}">移除</button>
      </div>
    `).join('');
    fileList.querySelectorAll<HTMLButtonElement>('[data-remove]').forEach((button) => {
      button.addEventListener('click', () => {
        selectedFiles.splice(Number(button.dataset.remove), 1);
        renderFiles();
      });
    });
  };

  const appendFiles = (list: FileList | File[]) => {
    const allowed = new Set(bootstrap?.site.allowed_mimes || []);
    const next = Array.from(list).filter((file) => file.type.startsWith('image/') && (!allowed.size || allowed.has(file.type)));
    selectedFiles = selectedFiles.concat(next);
    renderFiles();
  };

  const loadScriptOnce = (src: string, onload: () => void) => {
    const existing = document.querySelector<HTMLScriptElement>(`script[data-captcha-src="${src}"]`);
    if (existing) {
      if (existing.dataset.loaded === '1') onload();
      else existing.addEventListener('load', onload, { once: true });
      return;
    }
    const script = document.createElement('script');
    script.src = src;
    script.async = true;
    script.defer = true;
    script.dataset.captchaSrc = src;
    script.addEventListener('load', () => {
      script.dataset.loaded = '1';
      onload();
    });
    document.head.appendChild(script);
  };

  const resetCaptcha = () => {
    const cfg = bootstrap?.captcha;
    if (!cfg?.enabled) return;
    if (cfg.provider === 'turnstile' && window.turnstile && captchaWidgetId != null) window.turnstile.reset(captchaWidgetId);
    if (cfg.provider === 'hcaptcha' && window.hcaptcha && captchaWidgetId != null) window.hcaptcha.reset(captchaWidgetId);
    if (cfg.provider === 'recaptcha' && window.grecaptcha && captchaWidgetId != null) window.grecaptcha.reset(captchaWidgetId);
    captchaToken = '';
  };

  const uploadNow = () => {
    clearError();
    if (!selectedFiles.length) {
      showError('请先选择至少一张图片。');
      return;
    }

    const form = new FormData();
    selectedFiles.forEach((file) => form.append('files', file));
    if (captchaToken) form.append('captcha_token', captchaToken);

    uploadBtn.disabled = true;
    const xhr = new XMLHttpRequest();
    xhr.open('POST', '/upload');
    xhr.upload.addEventListener('progress', (event) => {
      if (event.lengthComputable) setProgress((event.loaded / event.total) * 100);
    });
    xhr.onreadystatechange = () => {
      if (xhr.readyState !== 4) return;
      uploadBtn.disabled = false;
      try {
        const data = JSON.parse(xhr.responseText || '{}');
        if (xhr.status >= 200 && xhr.status < 300 && data.ok && data.batch_id) {
          window.location.href = `/uploads/${data.batch_id}`;
          return;
        }
        showError(data.error || '上传失败');
        setProgress(0);
      } catch {
        showError('上传失败，服务端返回了不可解析的响应。');
      }
      resetCaptcha();
    };
    xhr.send(form);
  };

  const loadCaptchaWidget = () => {
    const cfg = bootstrap?.captcha;
    if (!cfg || captchaLoaded) return;
    captchaLoaded = true;
    captchaContainer.textContent = '正在加载验证组件...';
    const done = (token: string) => {
      captchaToken = token;
      captchaModal.classList.add('hidden');
      if (pendingUpload) uploadNow();
    };
    if (cfg.provider === 'turnstile') {
      loadScriptOnce('https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit', () => {
        captchaContainer.innerHTML = '<div id="turnstile-box"></div>';
        captchaWidgetId = window.turnstile.render('#turnstile-box', { sitekey: cfg.site_key, callback: done });
      });
      return;
    }
    if (cfg.provider === 'hcaptcha') {
      loadScriptOnce('https://js.hcaptcha.com/1/api.js?render=explicit', () => {
        captchaContainer.innerHTML = '<div id="hcaptcha-box"></div>';
        captchaWidgetId = window.hcaptcha.render('hcaptcha-box', { sitekey: cfg.site_key, callback: done });
      });
      return;
    }
    loadScriptOnce('https://www.google.com/recaptcha/api.js?render=explicit', () => {
      captchaContainer.innerHTML = '<div id="recaptcha-box"></div>';
      captchaWidgetId = window.grecaptcha.render('recaptcha-box', { sitekey: cfg.site_key, callback: done });
    });
  };

  const ensureCaptchaAndUpload = () => {
    if (!bootstrap?.captcha.enabled || captchaToken) {
      uploadNow();
      return;
    }
    pendingUpload = true;
    captchaModal.classList.remove('hidden');
    loadCaptchaWidget();
  };

  const loadBatch = async (batchID: string) => {
    showOnly('result');
    resultList.textContent = 'Loading...';
    const data = await getJSON<{ ok: boolean; batch_id: string; images: BatchImage[] }>(`/api/uploads/${encodeURIComponent(batchID)}`);
    resultList.innerHTML = data.images.map((image) => {
      const absolute = new URL(image.url, window.location.origin).href;
      return `
        <article class="result-item">
          <img class="result-thumb pixel-art" src="${image.url}" alt="" loading="lazy" />
          <div class="result-meta">
            <strong>${escapeHTML(image.name)}</strong>
            <div class="meta-line">${humanSize(image.size_bytes)} / ${escapeHTML(image.mime_type)} / ${image.width || '-'}x${image.height || '-'}</div>
            <div class="meta-line">${escapeHTML(absolute)}</div>
          </div>
          <button class="copy-btn" type="button" data-copy="${escapeHTML(absolute)}">复制</button>
        </article>
      `;
    }).join('');
  };

  const loadConfirm = async (imageID: string) => {
    showOnly('confirm');
    const data = await getJSON<{ message?: string }>(`/api/file/${encodeURIComponent(imageID)}/info`);
    confirmCopy.textContent = data.message || '该图片需要确认后访问。';
    confirmBtn.onclick = async () => {
      const consent = await fetch(`/api/file/${encodeURIComponent(imageID)}/consent`, { method: 'POST' });
      if (consent.ok) window.location.href = `/file/${imageID}`;
    };
  };

  const boot = async () => {
    bootstrap = await getJSON<Bootstrap>('/api/bootstrap');
    if (!bootstrap.initialized) {
      window.location.href = bootstrap.setup_url || '/setup';
      return;
    }
    document.querySelectorAll('[data-site-name]').forEach((node) => {
      node.textContent = bootstrap?.site.site_name || 'pic.js.gripe';
    });
    const limit = document.querySelector('[data-upload-limit]');
    if (limit) limit.textContent = `${humanSize(bootstrap.site.upload_max_bytes)} / file`;
    renderFiles();

    const path = window.location.pathname;
    const uploadMatch = path.match(/^\/uploads\/([^/]+)$/);
    const confirmMatch = path.match(/^\/file\/([^/]+)\/confirm$/);
    if (uploadMatch) await loadBatch(uploadMatch[1]);
    else if (confirmMatch) await loadConfirm(confirmMatch[1]);
    else showOnly('upload');
  };

  filesInput.addEventListener('change', (event) => appendFiles((event.target as HTMLInputElement).files || []));
  pickBtn.addEventListener('click', () => filesInput.click());
  clearBtn.addEventListener('click', () => {
    selectedFiles = [];
    clearError();
    renderFiles();
  });
  uploadBtn.addEventListener('click', ensureCaptchaAndUpload);
  captchaClose.addEventListener('click', () => {
    pendingUpload = false;
    captchaModal.classList.add('hidden');
  });
  ['dragenter', 'dragover'].forEach((eventName) => {
    dropZone.addEventListener(eventName, (event) => {
      event.preventDefault();
      dropZone.classList.add('is-dragging');
    });
  });
  ['dragleave', 'drop'].forEach((eventName) => dropZone.addEventListener(eventName, () => dropZone.classList.remove('is-dragging')));
  dropZone.addEventListener('drop', (event) => {
    event.preventDefault();
    if (event.dataTransfer?.files) appendFiles(event.dataTransfer.files);
  });
  document.addEventListener('click', async (event) => {
    const button = (event.target as HTMLElement).closest<HTMLButtonElement>('[data-copy]');
    if (!button) return;
    await navigator.clipboard.writeText(button.dataset.copy || '');
    button.textContent = '已复制';
    setTimeout(() => { button.textContent = '复制'; }, 1200);
  });
  boot().catch((error) => showError(error instanceof Error ? error.message : String(error)));
}

if (root?.dataset.page === 'login') {
  const params = new URLSearchParams(window.location.search);
  const message = document.getElementById('login-message');
  if (message && params.get('setup') === 'done') {
    message.textContent = '初始化完成，请使用刚创建的管理员账号登录。';
    message.classList.remove('hidden');
  }
}

if (root?.dataset.page === 'admin') {
  const status = document.getElementById('admin-status');
  const view = document.getElementById('admin-view') as HTMLElement;
  const section = root.dataset.adminSection || 'dashboard';
  document.querySelectorAll<HTMLAnchorElement>('[data-section-link]').forEach((link) => {
    if (link.dataset.sectionLink === section) link.setAttribute('aria-current', 'page');
  });

  const setTitle = (title: string, kicker = 'ADMIN') => {
    const h = document.getElementById('admin-title');
    const k = document.getElementById('admin-kicker');
    if (h) h.textContent = title;
    if (k) k.textContent = kicker;
  };

  const hiddenCSRF = (csrf: string) => `<input type="hidden" name="csrf_token" value="${escapeHTML(csrf || '')}">`;
  const textInput = (name: string, label: string, value = '', type = 'text') => `
    <label><span>${label}</span><input name="${name}" type="${type}" value="${escapeHTML(String(value || ''))}"></label>
  `;
  const areaInput = (name: string, label: string, value = '') => `
    <label><span>${label}</span><textarea name="${name}">${escapeHTML(String(value || ''))}</textarea></label>
  `;
  const checkbox = (name: string, label: string, checked: boolean) => `
    <label class="check-line"><input name="${name}" type="checkbox" ${checked ? 'checked' : ''}> <span>${label}</span></label>
  `;
  const selectInput = (name: string, label: string, value: string, options: string[]) => `
    <label><span>${label}</span><select name="${name}">${options.map((option) => `<option value="${option}" ${option === value ? 'selected' : ''}>${option}</option>`).join('')}</select></label>
  `;

  const renderDashboard = (data: any) => {
    setTitle(t('adminTitle'), 'DASHBOARD');
    view.innerHTML = `
      <section class="stat-grid" aria-label="Overview">
        <article class="pixel-panel stat-card"><span>${t('totalImages')}</span><strong>${data.total || 0}</strong></article>
        <article class="pixel-panel stat-card"><span>${t('recentImages')}</span><strong>${data.images?.length || 0}</strong></article>
        <article class="pixel-panel stat-card"><span>${t('auditLogs')}</span><strong>${data.audit_logs?.length || 0}</strong></article>
      </section>
      <section class="dashboard-grid">
        <article class="pixel-panel"><div class="panel-head"><div><p class="eyebrow">RECENT</p><h2>${t('recentImages')}</h2></div><a class="ghost-btn" href="/admin/images">${t('images')}</a></div><div class="admin-list" id="admin-images"></div></article>
        <article class="pixel-panel"><div class="panel-head"><div><p class="eyebrow">AUDIT</p><h2>${t('auditLogs')}</h2></div></div><div class="admin-list" id="admin-logs"></div></article>
      </section>
    `;
    renderImageList(data.images || [], document.getElementById('admin-images') as HTMLElement, true);
    renderLogs(data.audit_logs || [], document.getElementById('admin-logs') as HTMLElement);
  };

  const renderImageList = (images: any[], target: HTMLElement, compact = false) => {
    target.innerHTML = images.map((image: any) => compact ? `
      <a class="admin-list-item" href="/admin/images/${image.id}">
        <span><strong>${escapeHTML(image.name)}</strong><span class="meta-line">${humanSize(image.size_bytes || 0)} / ${escapeHTML(image.mime_type || '')}</span></span>
        <span>${escapeHTML(image.created_at || '')}</span>
      </a>
    ` : `
      <article class="admin-list-item admin-image-row">
        <img class="result-thumb pixel-art" src="/file/${image.id}" alt="">
        <span><strong>${escapeHTML(image.name)}</strong><span class="meta-line">${escapeHTML(image.id)} / ${humanSize(image.size_bytes || 0)}</span></span>
        <span>${escapeHTML(image.policy || '')}</span>
        <span>${image.deleted ? 'Deleted' : t('normal')}</span>
        <a class="ghost-btn" href="/admin/images/${image.id}">${t('edit')}</a>
      </article>
    `).join('') || t('noImages');
  };

  const renderLogs = (logs: any[], target: HTMLElement) => {
    target.innerHTML = logs.map((log: any) => `
      <div class="admin-list-item">
        <span><strong>${escapeHTML(log.action || '')}</strong><span class="meta-line">${escapeHTML(log.detail || '')}</span></span>
        <span>${escapeHTML(log.status || '')}</span>
      </div>
    `).join('') || t('noLogs');
  };

  const renderImages = async () => {
    setTitle(t('imageTitle'), 'IMAGES');
    const params = new URLSearchParams(window.location.search);
    const q = params.get('q') || '';
    view.innerHTML = `
      <section class="pixel-panel admin-card">
        <form class="pixel-form admin-filter" method="get" action="/admin/images">
          <input name="q" value="${escapeHTML(q)}" placeholder="${t('search')}">
          <button class="primary-btn" type="submit">${t('filter')}</button>
        </form>
      </section>
      <section class="pixel-panel admin-card">
        <div class="admin-list" id="admin-images-page">Loading...</div>
      </section>
    `;
    const data = await getJSON<any>(`/api/admin/images?${params.toString()}`);
    renderImageList(data.images || [], document.getElementById('admin-images-page') as HTMLElement);
  };

  const renderSettings = (data: any) => {
    const csrf = data.csrf_token || '';
    if (section === 'settings/site') {
      setTitle(t('siteTitle'), 'SITE');
      const s = data.site || {};
      view.innerHTML = `<section class="pixel-panel admin-card"><form class="pixel-form form-grid" method="post" action="/admin/settings/site">
        ${hiddenCSRF(csrf)}
        ${textInput('site_name', 'Site name', s.site_name)}
        ${textInput('site_description', 'Description', s.site_description)}
        ${textInput('seo_title', 'SEO title', s.seo_title)}
        ${textInput('seo_description', 'SEO description', s.seo_description)}
        ${textInput('seo_keywords', 'SEO keywords', s.seo_keywords)}
        ${textInput('upload_max_mb', 'Upload max MB', Math.round((s.upload_max_bytes || 10485760) / 1048576), 'number')}
        ${textInput('upload_rate_limit_per_min', 'Rate / min', s.upload_rate_limit_per_min || 20, 'number')}
        ${selectInput('default_access_mode', 'Access', s.default_access_mode || 'public', ['public'])}
        ${selectInput('default_hotlink_policy', 'Hotlink', s.default_hotlink_policy || 'allow', ['allow', 'deny'])}
        ${selectInput('default_geo_policy_mode', 'GEO', s.default_geo_policy_mode || 'none', ['none', 'block_selected', 'allow_selected'])}
        ${textInput('default_geo_countries_other', 'GEO countries', s.default_geo_countries)}
        ${textInput('allowed_mimes_other', 'Allowed MIME', s.allowed_mimes)}
        ${checkbox('default_require_confirm', 'Require confirmation by default', !!s.default_require_confirm)}
        ${areaInput('footer_html', 'Footer HTML', s.footer_html)}
        <button class="submit-btn" type="submit">${t('save')}</button>
      </form></section>`;
      return;
    }
    if (section === 'settings/captcha') {
      setTitle(t('captchaTitle'), 'CAPTCHA');
      const c = data.captcha || {};
      view.innerHTML = `<section class="pixel-panel admin-card"><form class="pixel-form form-grid" method="post" action="/admin/settings/captcha">
        ${hiddenCSRF(csrf)}${checkbox('enabled', 'Enabled', !!c.enabled)}
        ${selectInput('provider', 'Provider', c.provider || 'turnstile', ['turnstile', 'hcaptcha', 'recaptcha'])}
        ${textInput('site_key', 'Site key', c.site_key)}
        ${textInput('secret_key', 'Secret key', c.secret_key)}
        <button class="submit-btn" type="submit">${t('save')}</button>
      </form></section>`;
      return;
    }
    if (section === 'settings/telegram') {
      setTitle(t('telegramTitle'), 'TELEGRAM');
      const tg = data.telegram || {};
      view.innerHTML = `<section class="pixel-panel admin-card"><form class="pixel-form form-grid" method="post" action="/admin/settings/telegram">
        ${hiddenCSRF(csrf)}
        ${textInput('gateway_base_url', 'Gateway URL', tg.gateway_base_url)}
        ${textInput('bot_token', 'Bot token', tg.bot_token)}
        ${textInput('chat_id', 'Chat ID', tg.chat_id)}
        <button class="submit-btn" type="submit">${t('save')}</button>
      </form></section>`;
      return;
    }
    if (section === 'settings/cdn') {
      setTitle(t('cdnTitle'), 'CDN');
      const cf = data.cloudflare || {};
      view.innerHTML = `<section class="pixel-panel admin-card"><form class="pixel-form form-grid" method="post" action="/admin/settings/cdn">
        ${hiddenCSRF(csrf)}${checkbox('cache_enabled', 'Cache enabled', !!cf.cache_enabled)}
        ${textInput('cache_ttl_seconds', 'TTL seconds', cf.cache_ttl_seconds || 300, 'number')}
        ${textInput('zone_id', 'Zone ID', cf.zone_id)}
        ${textInput('api_token', 'API token', cf.api_token)}
        ${textInput('host', 'Host', cf.host || 'pic.js.gripe')}
        <button class="submit-btn" type="submit">${t('save')}</button>
      </form></section>`;
    }
  };

  const renderAccount = (data: any) => {
    setTitle(t('accountTitle'), 'ACCOUNT');
    view.innerHTML = `<section class="pixel-panel admin-card"><form class="pixel-form form-grid" method="post" action="/admin/account">
      ${hiddenCSRF(data.csrf_token || '')}
      ${textInput('current_password', 'Current password', '', 'password')}
      ${textInput('new_password', 'New password', '', 'password')}
      ${textInput('confirm_password', 'Confirm password', '', 'password')}
      <button class="submit-btn" type="submit">${t('save')}</button>
    </form></section>`;
  };

  getJSON<any>('/api/admin/summary').then(async (data) => {
    if (status) status.textContent = data.admin?.username || 'ONLINE';
    document.querySelector<HTMLInputElement>('[data-csrf-token]')?.setAttribute('value', data.csrf_token || '');
    if (section === 'dashboard') renderDashboard(data);
    else if (section === 'images') await renderImages();
    else if (section.startsWith('settings/')) renderSettings(data);
    else if (section === 'account') renderAccount(data);
  }).catch((error) => {
    if (status) status.textContent = 'ERROR';
    if (view) view.textContent = error instanceof Error ? error.message : String(error);
  });
}

declare global {
  interface Window {
    turnstile: any;
    hcaptcha: any;
    grecaptcha: any;
  }
}
