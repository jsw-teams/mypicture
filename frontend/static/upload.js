const app = document.querySelector("[data-mp-app]");
if (app) {
  const apiBase = String(app.dataset.apiBase || "").replace(/\/+$/, "");
  const input = app.querySelector("[data-mp-files]");
  const dropzone = app.querySelector("[data-mp-dropzone]");
  const uploadTray = app.querySelector("[data-mp-upload-tray]");
  const selection = app.querySelector("[data-mp-selection]");
  const resultList = app.querySelector("[data-mp-result-list]");
  const results = app.querySelector("[data-mp-results]");
  const message = app.querySelector("[data-mp-message]");
  const progress = app.querySelector("[data-mp-progress]");
  const progressFill = app.querySelector("[data-mp-progress-fill]");
  const chooseButton = app.querySelector("[data-mp-action=choose]");
  const clearButton = app.querySelector("[data-mp-action=clear]");
  const uploadButton = app.querySelector("[data-mp-action=upload]");
  const cancelButton = app.querySelector("[data-mp-action=cancel]");
  let files = [];
  const previewUrls = new Map();
  const maxBytes = 15000000;
  const maxBatchBytes = 15000000;
  const maxFiles = 10;
  let request = null;
  const iconReference = dropzone.querySelector("use")?.getAttribute("href") || "";
  const iconSprite = iconReference.includes("#") ? iconReference.slice(0, iconReference.lastIndexOf("#")) : "";

  input.accept = "image/png,image/jpeg,image/gif,image/webp";
  input.multiple = true;
  const sizeLabel = (size) => {
    const units = ["B", "KB", "MB", "GB"];
    let value = Number(size) || 0;
    let unit = 0;
    while (value >= 1000 && unit < units.length - 1) { value /= 1000; unit += 1; }
    return value.toFixed(unit && value < 10 ? 1 : 0) + " " + units[unit];
  };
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
  const setMessage = (text, kind) => {
    message.replaceChildren();
    message.dataset.kind = kind || "";
    if (!text) return;
    const icon = makeIcon(kind === "success" ? "circle-check" : kind === "error" ? "x" : "upload");
    if (icon) message.append(icon);
    const label = document.createElement("span");
    label.textContent = text;
    message.append(label);
  };
  const makeButton = (label, action, iconName, className) => {
    const button = document.createElement("button");
    button.type = "button";
    button.className = className || "mp-action-button mp-action-button--secondary";
    button.setAttribute("aria-label", label);
    button.title = label;
    const icon = makeIcon(iconName);
    if (icon) button.append(icon);
    button.addEventListener("click", action);
    return button;
  };
  const setIconButtonLabel = (button, label) => {
    if (!button) return;
    button.setAttribute("aria-label", label);
    button.title = label;
  };
  setIconButtonLabel(chooseButton, "选择图片");
  setIconButtonLabel(clearButton, "清空所选图片");
  setIconButtonLabel(uploadButton, "开始上传");
  setIconButtonLabel(cancelButton, "取消上传");
  const releasePreview = (file) => {
    const url = previewUrls.get(file);
    if (!url) return;
    URL.revokeObjectURL(url);
    previewUrls.delete(file);
  };
  const renderFiles = () => {
    selection.replaceChildren();
    uploadTray.classList.toggle("has-files", files.length > 0);
    selection.setAttribute("aria-label", files.length ? `待上传图片，共 ${files.length} 张` : "待上传图片");
    files.forEach((file) => {
      const row = document.createElement("article");
      row.className = "mp-item";
      row.setAttribute("role", "listitem");
      const thumbnail = document.createElement("img");
      thumbnail.className = "mp-item-image";
      thumbnail.alt = file.name;
      thumbnail.decoding = "async";
      const previewUrl = previewUrls.get(file);
      if (previewUrl) thumbnail.src = previewUrl;
      const copy = document.createElement("div");
      copy.className = "mp-item-copy";
      const name = document.createElement("span");
      name.className = "mp-item-name";
      name.textContent = file.name;
      const meta = document.createElement("span");
      meta.className = "mp-meta";
      meta.textContent = sizeLabel(file.size) + (file.type ? ", " + file.type : "");
      copy.append(name, meta);
      const remove = makeButton("移除 " + file.name, () => {
        files = files.filter((item) => item !== file);
        releasePreview(file);
        renderFiles();
        setMessage("", "");
      }, "x", "mp-item-remove");
      if (previewUrl) row.append(thumbnail);
      else {
        const placeholder = document.createElement("span");
        placeholder.className = "mp-item-image-placeholder";
        placeholder.setAttribute("aria-hidden", "true");
        const icon = makeIcon("photo");
        if (icon) placeholder.append(icon);
        row.append(placeholder);
      }
      row.append(copy, remove);
      selection.append(row);
    });
    uploadButton.disabled = files.length === 0 || Boolean(request);
    clearButton.hidden = files.length === 0;
    clearButton.disabled = files.length === 0 || Boolean(request);
  };
  const appendFiles = (incoming) => {
    if (request) { setMessage("当前传输完成后才能添加其他图片。", ""); return; }
    for (const file of Array.from(incoming || [])) {
      if (files.length >= maxFiles) { setMessage("每次最多选择 " + maxFiles + " 张图片。", "error"); break; }
      const looksLikeImage = ["image/png", "image/jpeg", "image/gif", "image/webp"].includes(file.type) || /\.(?:png|jpe?g|gif|webp)$/i.test(file.name);
      if (!looksLikeImage) { setMessage(file.name + " 不是可用的图片文件。", "error"); continue; }
      if (file.size <= 0 || file.size > maxBytes) { setMessage(file.name + " 超过单张大小限制（" + sizeLabel(maxBytes) + "）。", "error"); continue; }
      if (files.some((item) => item.name === file.name && item.size === file.size && item.lastModified === file.lastModified)) continue;
      const selectedBytes = files.reduce((sum, item) => sum + item.size, 0);
      if (selectedBytes + file.size > maxBatchBytes) { setMessage("每次上传总量不能超过 " + sizeLabel(maxBatchBytes) + "。", "error"); continue; }
      files.push(file);
      try { previewUrls.set(file, URL.createObjectURL(file)); } catch {}
    }
    renderFiles();
  };
  const safeURL = (value) => {
    try { const parsed = new URL(String(value || "")); return parsed.protocol === "https:" || parsed.protocol === "http:" ? parsed.href : ""; }
    catch { return ""; }
  };
  const renderResults = (images, originalName) => {
    for (const item of images || []) {
      const url = safeURL(item.url);
      if (!url) continue;
      const displayName = String(originalName || item.name || "图片");
      const row = document.createElement("article");
      row.className = "mp-result";
      row.setAttribute("role", "listitem");
      row.style.setProperty("--mp-result-order", String(resultList.childElementCount));
      const link = document.createElement("a");
      link.href = url;
      link.target = "_blank";
      link.rel = "noopener noreferrer";
      link.setAttribute("aria-label", "打开 " + displayName);
      const image = document.createElement("img");
      image.className = "mp-thumb";
      image.src = url;
      image.alt = displayName;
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
      name.textContent = displayName;
      const address = document.createElement("span");
      address.className = "mp-meta";
      address.textContent = url;
      copy.append(name, address);
      const copyButton = makeButton("复制链接", async () => {
        try {
          await navigator.clipboard.writeText(url);
          setIconButtonLabel(copyButton, "链接已复制");
          copyButton.querySelector("use")?.setAttribute("href", iconSprite + "#circle-check");
          window.setTimeout(() => {
            setIconButtonLabel(copyButton, "复制链接");
            copyButton.querySelector("use")?.setAttribute("href", iconSprite + "#copy");
          }, 1400);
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
    if (resultList.childElementCount) {
      results.hidden = false;
      app.classList.add("has-results");
    }
  };
  const resetProgress = () => {
    progress.hidden = true;
    progressFill.style.width = "0%";
    progress.removeAttribute("aria-valuenow");
    progress.setAttribute("aria-valuetext", "0%");
  };
  const finishRequest = () => {
    request = null;
    app.removeAttribute("aria-busy");
    cancelButton.hidden = true;
    chooseButton.disabled = false;
    clearButton.disabled = false;
    resetProgress();
    renderFiles();
  };
  const uploadOne = (file, index, count, completedBytes, totalBytes) => new Promise((resolve) => {
    const form = new FormData();
    const extension = /\.(png|jpe?g|gif|webp)$/i.exec(file.name)?.[1]?.toLowerCase().replace("jpeg", "jpg") || "img";
    form.append("files", file, "upload." + extension);
    const xhr = new XMLHttpRequest();
    request = xhr;
    xhr.open("POST", apiBase + "/upload");
    xhr.withCredentials = false;
    xhr.upload.addEventListener("progress", (event) => {
      if (!event.lengthComputable) {
        progress.classList.add("is-indeterminate");
        progress.removeAttribute("aria-valuenow");
        progress.setAttribute("aria-valuetext", "正在上传");
        return;
      }
      progress.classList.remove("is-indeterminate");
      const fileProgress = Math.max(0, Math.min(1, event.loaded / Math.max(1, event.total)));
      const value = Math.max(0, Math.min(100, Math.round((completedBytes + file.size * fileProgress) / Math.max(1, totalBytes) * 100)));
      progressFill.style.width = value + "%";
      progress.setAttribute("aria-valuenow", String(value));
      progress.setAttribute("aria-valuetext", value + "%");
    });
    const finish = (outcome) => {
      if (request === xhr) request = null;
      resolve(outcome);
    };
    xhr.addEventListener("load", () => {
      let data = {};
      try { data = JSON.parse(xhr.responseText || "{}"); } catch {}
      renderResults(Array.isArray(data.images) ? data.images : [], file.name);
      if (xhr.status >= 200 && xhr.status < 300 && data.ok) finish({ ok: true });
      else {
        const detail = String(data.error || "请检查图片格式和网络后重试。");
        finish({ ok: false, error: `上传失败（HTTP ${xhr.status}）：${detail}` });
      }
    });
    xhr.addEventListener("error", () => finish({ ok: false, error: "无法连接上传服务，请稍后重试。" }));
    xhr.addEventListener("abort", () => finish({ ok: false, aborted: true }));
    xhr.addEventListener("timeout", () => finish({ ok: false, error: "上传超时，请重试。" }));
    xhr.timeout = 20 * 60 * 1000;
    xhr.send(form);
    setMessage("上传 " + (index + 1) + " / " + count, "progress");
  });
  const sendUpload = async () => {
    if (!files.length || request) return;
    if (!apiBase) { setMessage("上传服务地址尚未配置。", "error"); return; }
    const pendingFiles = [...files];
    const totalBytes = pendingFiles.reduce((sum, file) => sum + file.size, 0);
    let completedBytes = 0;
    let completedFiles = 0;
    uploadButton.disabled = true;
    app.setAttribute("aria-busy", "true");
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
      releasePreview(file);
      const value = Math.max(0, Math.min(100, Math.round(completedBytes / Math.max(1, totalBytes) * 100)));
      progressFill.style.width = value + "%";
      progress.setAttribute("aria-valuenow", String(value));
      progress.setAttribute("aria-valuetext", value + "%");
    }
    if (completedFiles === pendingFiles.length) {
      files = [];
      input.value = "";
      setMessage("已完成 " + completedFiles + " 张", "success");
    }
    finishRequest();
  };
  chooseButton.addEventListener("click", () => input.click());
  clearButton.addEventListener("click", () => {
    files.forEach(releasePreview);
    files = [];
    input.value = "";
    renderFiles();
    setMessage("", "");
  });
  uploadButton.addEventListener("click", sendUpload);
  cancelButton.addEventListener("click", () => { if (request) request.abort(); });
  input.addEventListener("change", () => {
    appendFiles(input.files);
    input.value = "";
  });
  dropzone.addEventListener("keydown", (event) => {
    if (event.key === "Enter" || event.key === " ") { event.preventDefault(); input.click(); }
  });
  for (const type of ["dragenter", "dragover"]) uploadTray.addEventListener(type, (event) => { event.preventDefault(); uploadTray.classList.add("is-dragging"); });
  for (const type of ["dragleave", "drop"]) uploadTray.addEventListener(type, (event) => { event.preventDefault(); uploadTray.classList.remove("is-dragging"); });
  uploadTray.addEventListener("drop", (event) => appendFiles(event.dataTransfer?.files));
  renderFiles();
}
