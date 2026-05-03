(() => {
  document.querySelectorAll('[data-confirm]').forEach((el) => {
    el.addEventListener('click', (e) => {
      const msg = el.getAttribute('data-confirm') || '确认继续？';
      if (!window.confirm(msg)) e.preventDefault();
    });
  });

  document.querySelectorAll('.copy-btn').forEach((btn) => {
    btn.addEventListener('click', async () => {
      try {
        await navigator.clipboard.writeText(btn.dataset.copy || '');
      } catch (_) {}
    });
  });

  const escapeHTML = (value) => String(value).replace(/[&<>"']/g, (ch) => ({
    '&': '&amp;',
    '<': '&lt;',
    '>': '&gt;',
    '"': '&quot;',
    "'": '&#39;'
  }[ch]));

  const pickers = Array.from(document.querySelectorAll('[data-choice-picker]'));
  let activeDialog = null;

  const closePicker = (root) => {
    if (!root) return;
    const trigger = root.querySelector('[data-picker-trigger]');
    const dialog = root.querySelector('[data-picker-dialog]');
    if (!dialog || !dialog.open) return;
    dialog.close();
    trigger?.setAttribute('aria-expanded', 'false');
    if (activeDialog === dialog) activeDialog = null;
  };

  const closeAllPickers = (except) => {
    pickers.forEach((root) => {
      const dialog = root.querySelector('[data-picker-dialog]');
      if (dialog && dialog !== except) closePicker(root);
    });
  };

  pickers.forEach((root) => {
    const trigger = root.querySelector('[data-picker-trigger]');
    const dialog = root.querySelector('[data-picker-dialog]');
    const summary = root.querySelector('[data-picker-summary]');
    const search = root.querySelector('[data-picker-search]');
    const other = root.querySelector('[data-picker-other]');
    const clearBtn = root.querySelector('[data-picker-clear]');
    const closeBtns = root.querySelectorAll('[data-picker-close]');
    const items = Array.from(root.querySelectorAll('[data-picker-item]'));
    const checkboxes = Array.from(root.querySelectorAll('[data-picker-item] input[type="checkbox"]'));
    const noneLabel = trigger?.dataset.noneLabel || '未选择';
    const moreSuffix = trigger?.dataset.moreSuffix || '已选';

    const extraValues = () => (other?.value || '')
      .split(/[\s,;]+/)
      .map((v) => v.trim())
      .filter(Boolean);

    const selectedLabels = () => checkboxes
      .filter((el) => el.checked)
      .map((el) => {
        const label = el.closest('[data-picker-item]')?.querySelector('span');
        return label ? label.textContent.replace(/\s+/g, ' ').trim() : el.value;
      });

    const renderSummary = () => {
      if (!summary) return;
      const values = [...selectedLabels(), ...extraValues()];
      if (!values.length) {
        summary.innerHTML = `<span class="choice-picker-placeholder">${escapeHTML(noneLabel)}</span>`;
        return;
      }
      const preview = values.slice(0, 2);
      const more = values.length - preview.length;
      const chips = preview.map((v) => `<span class="choice-picker-pill">${escapeHTML(v)}</span>`).join('');
      const tail = more > 0 ? `<span class="choice-picker-pill choice-picker-pill-muted">+${more} ${escapeHTML(moreSuffix)}</span>` : '';
      summary.innerHTML = chips + tail;
    };

    const applyFilter = () => {
      const q = (search?.value || '').trim().toLowerCase();
      items.forEach((item) => {
        const text = item.textContent.toLowerCase();
        item.hidden = !!q && !text.includes(q);
      });
    };

    trigger?.addEventListener('click', () => {
      if (!dialog) return;
      if (dialog.open) {
        closePicker(root);
        return;
      }
      closeAllPickers(dialog);
      dialog.showModal();
      trigger.setAttribute('aria-expanded', 'true');
      activeDialog = dialog;
      window.requestAnimationFrame(() => search?.focus());
    });

    dialog?.addEventListener('click', (e) => {
      const rect = dialog.getBoundingClientRect();
      const inside = e.clientX >= rect.left && e.clientX <= rect.right && e.clientY >= rect.top && e.clientY <= rect.bottom;
      if (!inside) closePicker(root);
    });

    dialog?.addEventListener('close', () => {
      trigger?.setAttribute('aria-expanded', 'false');
      if (activeDialog === dialog) activeDialog = null;
    });

    closeBtns.forEach((btn) => btn.addEventListener('click', () => closePicker(root)));

    clearBtn?.addEventListener('click', () => {
      checkboxes.forEach((el) => {
        el.checked = false;
      });
      if (other) other.value = '';
      if (search) search.value = '';
      applyFilter();
      renderSummary();
    });

    checkboxes.forEach((el) => el.addEventListener('change', renderSummary));
    other?.addEventListener('input', renderSummary);
    search?.addEventListener('input', applyFilter);

    renderSummary();
    applyFilter();
  });

  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && activeDialog) {
      activeDialog.close();
    }
  });
})();
