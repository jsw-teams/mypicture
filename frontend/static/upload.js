const app = document.querySelector("[data-mp-app]");
if (app) {
  const apiBase = String(app.dataset.apiBase || "").replace(/\/+$/, "");
  const input = app.querySelector("[data-mp-files]");
  const dropzone = app.querySelector("[data-mp-dropzone]");
  const selection = app.querySelector("[data-mp-selection]");
  const resultList = app.querySelector("[data-mp-result-list]");
  const results = app.querySelector("[data-mp-results]");
  const preview = app.querySelector("[data-mp-preview]");
  const previewBlank = preview?.firstElementChild?.cloneNode(true) || null;
  const message = app.querySelector("[data-mp-message]");
  const progress = app.querySelector("[data-mp-progress]");
  const progressFill = app.querySelector("[data-mp-progress-fill]");
  const limit = app.querySelector("[data-mp-limit]");
  const chooseButton = app.querySelector("[data-mp-action=choose]");
  const clearButton = app.querySelector("[data-mp-action=clear]");
  const uploadButton = app.querySelector("[data-mp-action=upload]");
  const cancelButton = app.querySelector("[data-mp-action=cancel]");
  let files = [];
  let objectUrls = [];
  let maxBytes = 50 * 1024 * 1024;
  let maxFiles = 10;
  let uploadAvailable = false;
  let request = null;
  const iconReference = dropzone.querySelector("use")?.getAttribute("href") || "";
  const iconSprite = iconReference.includes("#") ? iconReference.slice(0, iconReference.lastIndexOf("#")) : "";

  input.accept = "image/png,image/jpeg,image/gif,image/webp";
  input.multiple = true;
  const sizeLabel = (size) => {
    const units = ["B", "KiB", "MiB", "GiB"];
    let value = Number(size) || 0;
    let unit = 0;
    while (value >= 1024 && unit < units.length - 1) { value /= 1024; unit += 1; }
    return value.toFixed(unit && value < 10 ? 1 : 0) + " " + units[unit];
  };
  const setMessage = (text, kind) => { message.textContent = text || ""; message.dataset.kind = kind || ""; };
  const releasePreviewUrls = () => { for (const url of objectUrls) URL.revokeObjectURL(url); objectUrls = []; };
  const makeIcon = (name) => {
    if (!iconSprite) return null;
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.classList.add("ep-icon");
    svg.setAttribute("aria-hidden", "true");
    svg.setAttribute("focusable", "false");
    svg.setAttribute("viewBox", "0 0 24 24");
    const use = document.createElementNS("http://www.w3.org/2000/svg", "use");
    use.setAttribute("href", iconSprite + "#" + name);
    svg.append(use);
    return svg;
  };
  const makeButton = (label, action, iconName, className) => {
    const button = document.createElement("button");
    button.type = "button";
    button.className = className || "mp-action-button mp-action-button--secondary";
    const icon = makeIcon(iconName);
    if (icon) button.append(icon);
    const text = document.createElement("span");
    text.className = "mp-button-label";
    text.textContent = label;
    button.append(text);
    button.addEventListener("click", action);
    return button;
  };
  const renderFiles = () => {
    releasePreviewUrls();
    selection.replaceChildren();
    files.forEach((file, index) => {
      const row = document.createElement("article");
      row.className = "mp-item";
      const image = document.createElement("img");
      image.className = "mp-thumb";
      image.alt = "";
      const objectURL = URL.createObjectURL(file);
      objectUrls.push(objectURL);
      image.src = objectURL;
      const copy = document.createElement("div");
      copy.className = "mp-item-copy";
      const name = document.createElement("span");
      name.className = "mp-item-name";
      name.textContent = file.name;
      const meta = document.createElement("span");
      meta.className = "mp-meta";
      meta.textContent = sizeLabel(file.size) + (file.type ? ", " + file.type : "");
      copy.append(name, meta);
      row.append(image, copy, makeButton("移除", () => { files.splice(index, 1); renderFiles(); setMessage("", ""); }, "x", "mp-item-remove"));
      selection.append(row);
    });
    if (preview) {
      if (files.length && objectUrls[0]) {
        const figure = document.createElement("figure");
        figure.className = "mp-preview-figure";
        const image = document.createElement("img");
        image.className = "mp-preview-image";
        image.src = objectUrls[0];
        image.alt = files[0].name;
        image.decoding = "async";
        const caption = document.createElement("figcaption");
        caption.className = "mp-preview-caption";
        caption.textContent = files.length > 1 ? files[0].name + "，共 " + files.length + " 张待上传" : files[0].name;
        figure.append(image, caption);
        preview.replaceChildren(figure);
      } else if (previewBlank) preview.replaceChildren(previewBlank.cloneNode(true));
    }
    uploadButton.disabled = files.length === 0 || Boolean(request) || !uploadAvailable;
  };
  const appendFiles = (incoming) => {
    if (request) { setMessage("当前传输完成后才能添加其他图片。", ""); return; }
    for (const file of Array.from(incoming || [])) {
      if (files.length >= maxFiles) { setMessage("每次最多选择 " + maxFiles + " 张图片。", "error"); break; }
      const looksLikeImage = ["image/png", "image/jpeg", "image/gif", "image/webp"].includes(file.type) || /\.(?:png|jpe?g|gif|webp)$/i.test(file.name);
      if (!looksLikeImage) { setMessage(file.name + " 不是可用的图片文件。", "error"); continue; }
      if (file.size <= 0 || file.size > maxBytes) { setMessage(file.name + " 超过单张大小限制（" + sizeLabel(maxBytes) + "）。", "error"); continue; }
      if (files.some((item) => item.name === file.name && item.size === file.size && item.lastModified === file.lastModified)) continue;
      files.push(file);
    }
    renderFiles();
  };
  const safeURL = (value) => {
    try { const parsed = new URL(String(value || "")); return parsed.protocol === "https:" || parsed.protocol === "http:" ? parsed.href : ""; }
    catch { return ""; }
  };
  const renderResults = (images) => {
    for (const item of images || []) {
      const url = safeURL(item.url);
      if (!url) continue;
      const row = document.createElement("article");
      row.className = "mp-result";
      const link = document.createElement("a");
      link.href = url;
      link.target = "_blank";
      link.rel = "noopener noreferrer";
      link.setAttribute("aria-label", "打开 " + String(item.name || "图片"));
      const image = document.createElement("img");
      image.className = "mp-thumb";
      image.src = url;
      image.alt = String(item.name || "已上传图片");
      image.loading = "lazy";
      image.decoding = "async";
      image.addEventListener("error", () => {
        const placeholder = document.createElement("span");
        placeholder.className = "mp-thumb-placeholder";
        placeholder.textContent = "预览暂不可用";
        image.replaceWith(placeholder);
      }, { once: true });
      link.append(image);
      const copy = document.createElement("div");
      copy.className = "mp-result-copy";
      const name = document.createElement("span");
      name.className = "mp-result-name";
      name.textContent = String(item.name || "图片");
      const address = document.createElement("span");
      address.className = "mp-meta";
      address.textContent = url;
      copy.append(name, address);
      const copyButton = makeButton("复制链接", async () => {
        try {
          await navigator.clipboard.writeText(url);
          copyButton.querySelector(".mp-button-label").textContent = "已复制";
          window.setTimeout(() => { copyButton.querySelector(".mp-button-label").textContent = "复制链接"; }, 1400);
        } catch {
          address.textContent = url;
          const range = document.createRange();
          range.selectNodeContents(address);
          const activeSelection = window.getSelection();
          activeSelection.removeAllRanges();
          activeSelection.addRange(range);
          setMessage("浏览器未允许复制，请选中链接后复制。", "error");
        }
      }, "copy", "mp-result-copy-button");
      row.append(link, copy, copyButton);
      resultList.append(row);
    }
    if (resultList.childElementCount) results.hidden = false;
  };
  const resetProgress = () => { progress.hidden = true; progressFill.style.width = "0%"; progress.removeAttribute("aria-valuenow"); };
  const finishRequest = () => {
    request = null;
    cancelButton.hidden = true;
    chooseButton.disabled = false;
    clearButton.disabled = false;
    resetProgress();
    renderFiles();
  };
  const uploadOne = (file, index, count, completedBytes, totalBytes) => new Promise((resolve) => {
    const form = new FormData();
    form.append("files", file, file.name);
    const xhr = new XMLHttpRequest();
    request = xhr;
    xhr.open("POST", apiBase + "/upload");
    xhr.withCredentials = false;
    xhr.upload.addEventListener("progress", (event) => {
      if (!event.lengthComputable) { progress.classList.add("is-indeterminate"); return; }
      progress.classList.remove("is-indeterminate");
      const fileProgress = Math.max(0, Math.min(1, event.loaded / Math.max(1, event.total)));
      const value = Math.max(0, Math.min(100, Math.round((completedBytes + file.size * fileProgress) / Math.max(1, totalBytes) * 100)));
      progressFill.style.width = value + "%";
      progress.setAttribute("aria-valuenow", String(value));
    });
    const finish = (outcome) => {
      if (request === xhr) request = null;
      resolve(outcome);
    };
    xhr.addEventListener("load", () => {
      let data = {};
      try { data = JSON.parse(xhr.responseText || "{}"); } catch {}
      renderResults(Array.isArray(data.images) ? data.images : []);
      if (xhr.status >= 200 && xhr.status < 300 && data.ok) finish({ ok: true });
      else finish({ ok: false, error: String(data.error || "上传未完成，请检查网络后重试。") });
    });
    xhr.addEventListener("error", () => finish({ ok: false, error: "无法连接上传服务，请稍后重试。" }));
    xhr.addEventListener("abort", () => finish({ ok: false, aborted: true }));
    xhr.addEventListener("timeout", () => finish({ ok: false, error: "上传超时，请重试。" }));
    xhr.timeout = 20 * 60 * 1000;
    xhr.send(form);
    setMessage("正在传输第 " + (index + 1) + " / " + count + " 张图片", "");
  });
  const sendUpload = async () => {
    if (!files.length || request) return;
    if (!uploadAvailable) { setMessage("上传通道尚未配置，仍可先选择并预览本地图片。", "error"); return; }
    if (!apiBase) { setMessage("上传服务地址尚未配置。", "error"); return; }
    const pendingFiles = [...files];
    const totalBytes = pendingFiles.reduce((sum, file) => sum + file.size, 0);
    let completedBytes = 0;
    let completedFiles = 0;
    uploadButton.disabled = true;
    cancelButton.hidden = false;
    chooseButton.disabled = true;
    clearButton.disabled = true;
    progress.hidden = false;
    for (let index = 0; index < pendingFiles.length; index++) {
      const file = pendingFiles[index];
      const outcome = await uploadOne(file, index, pendingFiles.length, completedBytes, totalBytes);
      if (!outcome.ok) {
        files = pendingFiles.slice(index);
        setMessage(outcome.aborted ? "上传已取消，未完成图片仍保留，可重新上传。" : outcome.error, outcome.aborted ? "" : "error");
        break;
      }
      completedBytes += file.size;
      completedFiles++;
      const value = Math.max(0, Math.min(100, Math.round(completedBytes / Math.max(1, totalBytes) * 100)));
      progressFill.style.width = value + "%";
      progress.setAttribute("aria-valuenow", String(value));
    }
    if (completedFiles === pendingFiles.length) {
      files = [];
      input.value = "";
      setMessage("上传完成，预览和图片链接已生成。", "success");
    }
    finishRequest();
  };
  chooseButton.addEventListener("click", () => input.click());
  clearButton.addEventListener("click", () => { files = []; input.value = ""; renderFiles(); setMessage("", ""); });
  uploadButton.addEventListener("click", sendUpload);
  cancelButton.addEventListener("click", () => { if (request) request.abort(); });
  input.addEventListener("change", () => appendFiles(input.files));
  dropzone.addEventListener("keydown", (event) => {
    if (event.key === "Enter" || event.key === " ") { event.preventDefault(); input.click(); }
  });
  for (const type of ["dragenter", "dragover"]) dropzone.addEventListener(type, (event) => { event.preventDefault(); dropzone.classList.add("is-dragging"); });
  for (const type of ["dragleave", "drop"]) dropzone.addEventListener(type, (event) => { event.preventDefault(); dropzone.classList.remove("is-dragging"); });
  dropzone.addEventListener("drop", (event) => appendFiles(event.dataTransfer.files));
  fetch(apiBase + "/api/bootstrap", { credentials: "omit", headers: { Accept: "application/json" } })
    .then((response) => { if (!response.ok) throw new Error("服务不可用"); return response.json(); })
    .then((data) => {
      if (Number.isFinite(Number(data.upload?.max_bytes))) maxBytes = Number(data.upload.max_bytes);
      if (Number.isFinite(Number(data.upload?.max_files))) maxFiles = Number(data.upload.max_files);
      uploadAvailable = data.upload?.available === true;
      limit.textContent = "单张最大 " + sizeLabel(maxBytes) + "，每次操作最多选择 " + maxFiles + " 张。";
      if (!uploadAvailable) setMessage("上传通道尚未配置，仍可先选择并预览本地图片。", "");
      renderFiles();
    })
    .catch(() => setMessage("暂时无法连接上传服务；仍可先选择并预览本地图片。", ""));
  renderFiles();
}
