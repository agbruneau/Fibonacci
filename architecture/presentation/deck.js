/* ==========================================================================
   Moteur interactif de présentation — Monorepo agbruneau/Fibonacci
   Script classique autonome (compatible file:/// sans CORS ni CDN)
   Consomme window.FIB_SLIDES et window.FIB_DIAGRAMS
   ========================================================================== */
(function () {
  'use strict';

  const THUMB_BASE_WIDTH = 1280;
  const THEME_STORAGE_KEY = 'fibonacci-presentation-theme';

  const state = {
    slides: [],
    diagrams: {},
    currentIndex: 0,
    tocOpen: false,
    gridOpen: false,
    notesOpen: false,
    helpOpen: false,
    highContrast: false,
    lastFocusedBeforeModal: null,
    gridResizeObserver: null,
    touchStartX: 0,
    touchStartY: 0,
    touchTracking: false
  };

  const dom = {};

  function qs(id) {
    return document.getElementById(id);
  }

  function escapeHtml(value) {
    return String(value == null ? '' : value)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  function sanitizeAccent(accent) {
    const allowed = { neutral: true, cpu: true, poly: true, gpu: true, hybrid: true, colab: true, emerald: true };
    return allowed[accent] ? accent : 'neutral';
  }

  function sanitizeLayout(layout) {
    const allowed = {
      hero: true,
      'split-diagram': true,
      'diagram-focus': true,
      cards: true,
      table: true,
      decision: true
    };
    return allowed[layout] ? layout : 'cards';
  }

  function padIndex(n) {
    return String(n).padStart(2, '0');
  }

  /**
   * Préfixe tous les IDs internes d'un SVG (id, url(#...), href="#...")
   * pour garantir zéro collision dans le DOM (y compris en vue grille).
   */
  function scopeSvgIds(svgString, prefix) {
    if (!svgString || !prefix) return svgString || '';
    const ids = new Set();
    svgString.replace(/\bid="([^"]+)"/g, function (_, id) {
      ids.add(id);
      return _;
    });
    if (ids.size === 0) return svgString;

    let result = svgString;
    ids.forEach(function (id) {
      const escaped = id.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
      const nextId = prefix + id;
      result = result
        .replace(new RegExp('\\bid="' + escaped + '"', 'g'), 'id="' + nextId + '"')
        .replace(new RegExp('url\\(#' + escaped + '\\)', 'g'), 'url(#' + nextId + ')')
        .replace(new RegExp('\\b(xlink:)?href="#' + escaped + '"', 'g'), '$1href="#' + nextId + '"');
    });
    return result;
  }

  function renderDiagramMarkup(diagramId, idPrefix) {
    if (!diagramId) return '';
    const raw = state.diagrams && state.diagrams[diagramId];
    if (!raw) {
      return (
        '<div class="slide__diagram">' +
        '<div class="diagram-missing">Diagramme introuvable : ' +
        escapeHtml(diagramId) +
        '</div></div>'
      );
    }
    const svg = idPrefix ? scopeSvgIds(raw, idPrefix) : raw;
    return '<div class="slide__diagram">' + svg + '</div>';
  }

  function renderSourcesMarkup(sources, index, total) {
    let sourcesHtml = '';
    if (Array.isArray(sources) && sources.length > 0) {
      const links = sources
        .filter(function (item) {
          return item && item.label && item.href;
        })
        .map(function (item) {
          return (
            '<a class="slide__source-link" href="' +
            escapeHtml(item.href) +
            '" target="_blank" rel="noopener noreferrer">' +
            escapeHtml(item.label) +
            '</a>'
          );
        })
        .join('');

      if (links) {
        sourcesHtml =
          '<div class="slide__sources">' +
          '<span class="slide__sources-label">Sources</span>' +
          links +
          '</div>';
      }
    }

    return (
      '<footer class="slide__footer">' +
      (sourcesHtml || '<div class="slide__sources"></div>') +
      '<span class="slide__index">' +
      padIndex(index + 1) +
      ' / ' +
      padIndex(total) +
      '</span>' +
      '</footer>'
    );
  }

  function buildSlideElement(slide, index, total, options) {
    const opts = options || {};
    const layout = sanitizeLayout(slide.layout);
    const accent = sanitizeAccent(slide.accent);
    const hasDiagram = Boolean(slide.diagramId);
    const titleTag = index === 0 || layout === 'hero' ? 'h1' : 'h2';

    const sectionEl = document.createElement('section');
    sectionEl.className = 'slide slide--' + layout;
    sectionEl.setAttribute('data-slide-index', String(index));
    sectionEl.setAttribute('data-slide-id', slide.id || 'slide-' + (index + 1));
    sectionEl.setAttribute('data-accent', accent);
    if (!opts.isThumbnail) {
      sectionEl.setAttribute('aria-hidden', 'true');
      sectionEl.setAttribute('aria-label', 'Diapositive ' + (index + 1) + ' : ' + (slide.title || ''));
    }

    const headerHtml =
      '<header class="slide__header">' +
      (slide.kicker ? '<p class="slide__kicker">' + escapeHtml(slide.kicker) + '</p>' : '') +
      '<' +
      titleTag +
      ' class="slide__title">' +
      escapeHtml(slide.title || '') +
      '</' +
      titleTag +
      '>' +
      (slide.subtitle ? '<p class="slide__subtitle">' + escapeHtml(slide.subtitle) + '</p>' : '') +
      '</header>';

    const diagramPrefix = opts.svgPrefix || '';
    const diagramHtml = hasDiagram ? renderDiagramMarkup(slide.diagramId, diagramPrefix) : '';
    const contentHtml = '<div class="slide__content">' + (slide.html || '') + '</div>';

    let bodyInner = '';
    if (layout === 'diagram-focus') {
      bodyInner = diagramHtml + contentHtml;
    } else if (layout === 'split-diagram' || layout === 'decision') {
      bodyInner = contentHtml + diagramHtml;
    } else {
      bodyInner = contentHtml + diagramHtml;
    }

    const bodyClass = 'slide__body' + (hasDiagram ? ' has-diagram' : '');
    const footerHtml = renderSourcesMarkup(slide.sources, index, total);

    sectionEl.innerHTML =
      headerHtml + '<div class="' + bodyClass + '">' + bodyInner + '</div>' + footerHtml;

    initDecisionPickers(sectionEl, opts.isThumbnail);

    if (opts.isThumbnail) {
      // Évite toute collision d'ID ou de focus dans les miniatures de la vue grille
      sectionEl.querySelectorAll('[id]').forEach(function (el) {
        if (!el.closest('svg')) {
          el.removeAttribute('id');
        }
      });
      sectionEl.querySelectorAll('a, button, input, select, textarea, [tabindex]').forEach(function (el) {
        el.setAttribute('tabindex', '-1');
      });
    }

    return sectionEl;
  }

  /**
   * Initialise les sélecteurs interactifs .decision-picker :
   * clic sur .decision-btn[data-target] -> active .decision-panel[data-panel]
   * avec synchronisation aria-pressed et aria-selected.
   */
  function initDecisionPickers(rootEl, isThumbnail) {
    const pickers = rootEl.querySelectorAll('.decision-picker');
    pickers.forEach(function (picker) {
      const buttons = Array.from(picker.querySelectorAll('.decision-btn[data-target]'));
      const panels = Array.from(picker.querySelectorAll('.decision-panel[data-panel]'));
      if (buttons.length === 0) return;

      // Si les boutons sont enfants directs du picker, les regroupe en barre horizontale
      const directBtns = buttons.filter(function (btn) {
        return btn.parentElement === picker;
      });
      if (directBtns.length > 0) {
        const bar = document.createElement('div');
        bar.className = 'decision-bar';
        bar.setAttribute('role', 'tablist');
        picker.insertBefore(bar, directBtns[0]);
        directBtns.forEach(function (btn) {
          bar.appendChild(btn);
        });
      }

      function activateTarget(targetId) {
        buttons.forEach(function (btn) {
          const isMatch = btn.getAttribute('data-target') === targetId;
          btn.classList.toggle('is-active', isMatch);
          btn.setAttribute('aria-pressed', isMatch ? 'true' : 'false');
          btn.setAttribute('aria-selected', isMatch ? 'true' : 'false');
        });
        panels.forEach(function (panel) {
          const isMatch = panel.getAttribute('data-panel') === targetId;
          panel.classList.toggle('is-active', isMatch);
          panel.hidden = !isMatch;
        });
      }

      const initiallyActive = buttons.find(function (btn) {
        return (
          btn.classList.contains('is-active') ||
          btn.getAttribute('aria-pressed') === 'true' ||
          btn.getAttribute('aria-selected') === 'true'
        );
      });

      buttons.forEach(function (btn) {
        if (!btn.hasAttribute('type')) {
          btn.setAttribute('type', 'button');
        }
        if (!isThumbnail) {
          btn.addEventListener('click', function () {
            const target = btn.getAttribute('data-target');
            if (target) activateTarget(target);
          });
        }
      });

      const defaultTarget = (initiallyActive || buttons[0]).getAttribute('data-target');
      if (defaultTarget) {
        activateTarget(defaultTarget);
      }
    });
  }

  function renderStage() {
    dom.stage.innerHTML = '';
    const usedDiagramIds = new Set();

    state.slides.forEach(function (slide, index) {
      let svgPrefix = '';
      if (slide.diagramId) {
        if (usedDiagramIds.has(slide.diagramId)) {
          svgPrefix = 's' + index + '-';
        }
        usedDiagramIds.add(slide.diagramId);
      }
      const el = buildSlideElement(slide, index, state.slides.length, {
        isThumbnail: false,
        svgPrefix: svgPrefix
      });
      dom.stage.appendChild(el);
    });
  }

  function renderToc() {
    dom.tocList.innerHTML = '';
    const groups = [];
    const groupMap = new Map();

    state.slides.forEach(function (slide, index) {
      const sectionName = slide.section || 'Présentation';
      let group = groupMap.get(sectionName);
      if (!group) {
        group = { name: sectionName, items: [] };
        groupMap.set(sectionName, group);
        groups.push(group);
      }
      group.items.push({ slide: slide, index: index });
    });

    groups.forEach(function (group) {
      const wrapper = document.createElement('div');
      wrapper.className = 'toc-group';

      const heading = document.createElement('p');
      heading.className = 'toc-group__label';
      heading.textContent = group.name;
      wrapper.appendChild(heading);

      const list = document.createElement('div');
      list.className = 'toc-group__items';

      group.items.forEach(function (entry) {
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'toc-item';
        btn.setAttribute('data-toc-index', String(entry.index));
        btn.setAttribute('data-accent', sanitizeAccent(entry.slide.accent));
        btn.innerHTML =
          '<span class="toc-item__num">' +
          padIndex(entry.index + 1) +
          '</span>' +
          '<span class="toc-item__title">' +
          escapeHtml(entry.slide.title || 'Diapositive ' + (entry.index + 1)) +
          '</span>';

        btn.addEventListener('click', function () {
          goToSlide(entry.index, { updateHash: true });
          closeToc();
        });
        list.appendChild(btn);
      });

      wrapper.appendChild(list);
      dom.tocList.appendChild(wrapper);
    });
  }

  function updateThumbnailScales() {
    const previews = dom.gridBoard.querySelectorAll('.grid-tile__preview');
    previews.forEach(function (preview) {
      const width = preview.clientWidth;
      if (width > 0) {
        const scale = width / THUMB_BASE_WIDTH;
        const canvas = preview.querySelector('.grid-tile__canvas');
        if (canvas) {
          canvas.style.setProperty('--thumb-scale', String(scale));
        }
      }
    });
  }

  function populateGrid() {
    dom.gridBoard.innerHTML = '';

    state.slides.forEach(function (slide, index) {
      const tile = document.createElement('button');
      tile.type = 'button';
      tile.className = 'grid-tile' + (index === state.currentIndex ? ' is-current' : '');
      tile.setAttribute('data-grid-index', String(index));
      tile.setAttribute('data-accent', sanitizeAccent(slide.accent));
      tile.setAttribute('aria-label', 'Aller à la diapositive ' + (index + 1) + ' : ' + (slide.title || ''));

      const preview = document.createElement('div');
      preview.className = 'grid-tile__preview';
      preview.setAttribute('aria-hidden', 'true');

      const canvas = document.createElement('div');
      canvas.className = 'grid-tile__canvas';

      const thumbSlide = buildSlideElement(slide, index, state.slides.length, {
        isThumbnail: true,
        svgPrefix: 'grid-' + index + '-'
      });
      canvas.appendChild(thumbSlide);
      preview.appendChild(canvas);

      const meta = document.createElement('div');
      meta.className = 'grid-tile__meta';
      meta.innerHTML =
        '<span class="grid-tile__num">' +
        padIndex(index + 1) +
        '</span>' +
        '<span class="grid-tile__title">' +
        escapeHtml(slide.title || '') +
        '</span>';

      tile.appendChild(preview);
      tile.appendChild(meta);

      tile.addEventListener('click', function () {
        goToSlide(index, { updateHash: true });
        closeGrid();
      });

      dom.gridBoard.appendChild(tile);
    });

    requestAnimationFrame(updateThumbnailScales);
  }

  function clearGrid() {
    dom.gridBoard.innerHTML = '';
  }

  function renderSpeakerNotes(slide, index) {
    dom.notesSlideTitle.textContent = padIndex(index + 1) + ' — ' + (slide.title || '');
    const raw = (slide.notes || '').trim();
    if (!raw) {
      dom.notesBody.innerHTML = '<p>Aucune note d\'orateur pour cette diapositive.</p>';
      return;
    }
    const paragraphs = raw.split(/\n{2,}/).map(function (chunk) {
      return '<p>' + escapeHtml(chunk).replace(/\n/g, '<br>') + '</p>';
    });
    dom.notesBody.innerHTML = paragraphs.join('');
  }

  function resolveIndexFromHash(hashValue) {
    if (!hashValue) return -1;
    const cleaned = decodeURIComponent(String(hashValue).replace(/^#/, '')).trim();
    if (!cleaned) return -1;

    const numMatch = cleaned.match(/^slide-(\d+)$/i);
    if (numMatch) {
      const idx = parseInt(numMatch[1], 10) - 1;
      if (idx >= 0 && idx < state.slides.length) return idx;
    }

    const exactIdx = state.slides.findIndex(function (s) {
      return s.id && s.id.toLowerCase() === cleaned.toLowerCase();
    });
    return exactIdx;
  }

  function syncUrlHash(slide, index) {
    const nextHash = '#' + (slide.id || 'slide-' + (index + 1));
    if (window.location.hash === nextHash) return;
    try {
      window.history.replaceState(null, '', nextHash);
    } catch (_) {
      window.location.hash = nextHash;
    }
  }

  function goToSlide(targetIndex, options) {
    const opts = options || {};
    const total = state.slides.length;
    if (total === 0) return;

    const index = Math.max(0, Math.min(total - 1, targetIndex));
    state.currentIndex = index;

    const slide = state.slides[index];
    const accent = sanitizeAccent(slide.accent);
    dom.app.setAttribute('data-accent', accent);

    const slideEls = dom.stage.querySelectorAll('.slide');
    slideEls.forEach(function (el, i) {
      const active = i === index;
      el.classList.toggle('is-active', active);
      el.setAttribute('aria-hidden', active ? 'false' : 'true');
      if (active) {
        const body = el.querySelector('.slide__body');
        if (body) body.scrollTop = 0;
      }
    });

    // Mise à jour barre supérieure & progression
    dom.sectionText.textContent = slide.section || 'Architecture globale';
    dom.counter.textContent = index + 1 + ' / ' + total;
    dom.btnPrev.disabled = index === 0;
    dom.btnNext.disabled = index === total - 1;

    const pct = ((index + 1) / total) * 100;
    dom.progressFill.style.width = pct.toFixed(2) + '%';
    dom.progressTrack.setAttribute('aria-valuemax', String(total));
    dom.progressTrack.setAttribute('aria-valuenow', String(index + 1));

    // Synchronisation sommaire
    dom.tocList.querySelectorAll('.toc-item').forEach(function (item) {
      const itemIdx = parseInt(item.getAttribute('data-toc-index'), 10);
      if (itemIdx === index) {
        item.setAttribute('aria-current', 'page');
      } else {
        item.removeAttribute('aria-current');
      }
    });

    // Synchronisation notes d'orateur
    renderSpeakerNotes(slide, index);

    // Titre de l'onglet
    document.title = (slide.title ? slide.title + ' — ' : '') + 'Fibonacci Architecture';

    if (opts.updateHash !== false) {
      syncUrlHash(slide, index);
    }
  }

  /* ------------------------------------------------------------------------
     Gestion des panneaux & modales (Sommaire, Grille, Notes, Aide, Plein écran)
     ------------------------------------------------------------------------ */
  function openToc() {
    closeGrid();
    closeHelp();
    state.lastFocusedBeforeModal = document.activeElement;
    state.tocOpen = true;
    dom.tocBackdrop.hidden = false;
    dom.tocDrawer.hidden = false;
    dom.btnToc.setAttribute('aria-expanded', 'true');
    const activeItem = dom.tocList.querySelector('[aria-current="page"]') || dom.btnTocClose;
    if (activeItem) activeItem.focus();
  }

  function closeToc(restoreFocus) {
    if (!state.tocOpen) return;
    state.tocOpen = false;
    dom.tocBackdrop.hidden = true;
    dom.tocDrawer.hidden = true;
    dom.btnToc.setAttribute('aria-expanded', 'false');
    if (restoreFocus && dom.btnToc) dom.btnToc.focus();
  }

  function toggleToc() {
    if (state.tocOpen) closeToc(true);
    else openToc();
  }

  function openGrid() {
    closeToc();
    closeHelp();
    state.lastFocusedBeforeModal = document.activeElement;
    state.gridOpen = true;
    dom.gridModal.hidden = false;
    dom.btnGrid.setAttribute('aria-expanded', 'true');
    populateGrid();
    const currentTile = dom.gridBoard.querySelector('.grid-tile.is-current') || dom.btnGridClose;
    if (currentTile) currentTile.focus();
  }

  function closeGrid(restoreFocus) {
    if (!state.gridOpen) return;
    state.gridOpen = false;
    dom.gridModal.hidden = true;
    dom.btnGrid.setAttribute('aria-expanded', 'false');
    clearGrid();
    if (restoreFocus && dom.btnGrid) dom.btnGrid.focus();
  }

  function toggleGrid() {
    if (state.gridOpen) closeGrid(true);
    else openGrid();
  }

  function openNotes() {
    state.notesOpen = true;
    dom.notesPanel.hidden = false;
    dom.btnNotes.setAttribute('aria-expanded', 'true');
    const slide = state.slides[state.currentIndex];
    if (slide) renderSpeakerNotes(slide, state.currentIndex);
  }

  function closeNotes(restoreFocus) {
    if (!state.notesOpen) return;
    state.notesOpen = false;
    dom.notesPanel.hidden = true;
    dom.btnNotes.setAttribute('aria-expanded', 'false');
    if (restoreFocus && dom.btnNotes) dom.btnNotes.focus();
  }

  function toggleNotes() {
    if (state.notesOpen) closeNotes(true);
    else openNotes();
  }

  function openHelp() {
    closeToc();
    closeGrid();
    state.lastFocusedBeforeModal = document.activeElement;
    state.helpOpen = true;
    dom.helpModal.hidden = false;
    dom.btnHelp.setAttribute('aria-expanded', 'true');
    dom.btnHelpClose.focus();
  }

  function closeHelp(restoreFocus) {
    if (!state.helpOpen) return;
    state.helpOpen = false;
    dom.helpModal.hidden = true;
    dom.btnHelp.setAttribute('aria-expanded', 'false');
    if (restoreFocus && dom.btnHelp) dom.btnHelp.focus();
  }

  function toggleHelp() {
    if (state.helpOpen) closeHelp(true);
    else openHelp();
  }

  function toggleFullscreen() {
    if (!document.fullscreenEnabled) return;
    if (document.fullscreenElement) {
      document.exitFullscreen().catch(function () {});
    } else {
      document.documentElement.requestFullscreen().catch(function () {});
    }
  }

  function syncFullscreenButton() {
    const isFs = Boolean(document.fullscreenElement);
    dom.btnFullscreen.setAttribute('aria-pressed', isFs ? 'true' : 'false');
  }

  function applyHighContrast(enabled, persist) {
    state.highContrast = Boolean(enabled);
    if (state.highContrast) {
      document.documentElement.setAttribute('data-theme', 'high-contrast');
    } else {
      document.documentElement.removeAttribute('data-theme');
    }
    if (dom.btnContrast) {
      dom.btnContrast.setAttribute('aria-pressed', state.highContrast ? 'true' : 'false');
    }
    if (persist) {
      try {
        window.localStorage.setItem(THEME_STORAGE_KEY, state.highContrast ? 'high-contrast' : 'blueprint');
      } catch (_) {
        // Stockage indisponible (navigation privée ou restriction file://)
      }
    }
  }

  function toggleHighContrast() {
    applyHighContrast(!state.highContrast, true);
  }

  function loadInitialTheme() {
    let preferred = '';
    try {
      const params = new URLSearchParams(window.location.search);
      preferred = params.get('theme') || '';
    } catch (_) {
      preferred = '';
    }
    if (!preferred) {
      try {
        preferred = window.localStorage.getItem(THEME_STORAGE_KEY) || '';
      } catch (_) {
        preferred = '';
      }
    }
    applyHighContrast(preferred === 'high-contrast', false);
  }

  function hasBlockingOverlay() {
    return state.tocOpen || state.gridOpen || state.helpOpen;
  }

  function isEditableTarget(target) {
    if (!target) return false;
    const tag = target.tagName;
    return (
      tag === 'INPUT' ||
      tag === 'TEXTAREA' ||
      tag === 'SELECT' ||
      Boolean(target.isContentEditable)
    );
  }

  function isInteractiveControl(target) {
    if (!target || !target.closest) return false;
    return Boolean(target.closest('button, a, summary, [role="button"], [role="tab"]'));
  }

  function handleKeyDown(event) {
    if (event.isComposing) return;
    if (event.ctrlKey || event.metaKey || event.altKey) return;
    if (isEditableTarget(event.target)) return;

    const key = event.key;

    if (key === 'Escape') {
      if (state.helpOpen) {
        event.preventDefault();
        closeHelp(true);
      } else if (state.gridOpen) {
        event.preventDefault();
        closeGrid(true);
      } else if (state.tocOpen) {
        event.preventDefault();
        closeToc(true);
      } else if (state.notesOpen) {
        event.preventDefault();
        closeNotes(true);
      }
      return;
    }

    if (key === '?') {
      event.preventDefault();
      toggleHelp();
      return;
    }

    const lower = key.toLowerCase();
    if (lower === 't') {
      event.preventDefault();
      toggleToc();
      return;
    }
    if (lower === 'g') {
      event.preventDefault();
      toggleGrid();
      return;
    }
    if (lower === 'n') {
      event.preventDefault();
      toggleNotes();
      return;
    }
    if (lower === 'c') {
      event.preventDefault();
      toggleHighContrast();
      return;
    }
    if (lower === 'f') {
      event.preventDefault();
      toggleFullscreen();
      return;
    }

    // Ne détourne pas la navigation des diapositives si une modale est ouverte
    if (hasBlockingOverlay()) return;

    if (key === 'ArrowRight' || key === 'PageDown') {
      event.preventDefault();
      goToSlide(state.currentIndex + 1, { updateHash: true });
      return;
    }

    if (key === 'ArrowLeft' || key === 'PageUp') {
      event.preventDefault();
      goToSlide(state.currentIndex - 1, { updateHash: true });
      return;
    }

    if (key === ' ' || key === 'Spacebar') {
      // Laisse Espace activer les boutons/liens focalisés (ex. .decision-btn)
      if (isInteractiveControl(event.target)) return;
      event.preventDefault();
      goToSlide(state.currentIndex + (event.shiftKey ? -1 : 1), { updateHash: true });
      return;
    }

    if (key === 'Home') {
      event.preventDefault();
      goToSlide(0, { updateHash: true });
      return;
    }

    if (key === 'End') {
      event.preventDefault();
      goToSlide(state.slides.length - 1, { updateHash: true });
    }
  }

  function bindEvents() {
    dom.btnPrev.addEventListener('click', function () {
      goToSlide(state.currentIndex - 1, { updateHash: true });
    });

    dom.btnNext.addEventListener('click', function () {
      goToSlide(state.currentIndex + 1, { updateHash: true });
    });

    dom.brandHome.addEventListener('click', function (event) {
      event.preventDefault();
      goToSlide(0, { updateHash: true });
    });

    dom.btnToc.addEventListener('click', toggleToc);
    dom.btnTocClose.addEventListener('click', function () {
      closeToc(true);
    });
    dom.tocBackdrop.addEventListener('click', function () {
      closeToc(true);
    });

    dom.btnGrid.addEventListener('click', toggleGrid);
    dom.btnGridClose.addEventListener('click', function () {
      closeGrid(true);
    });
    dom.gridModal.addEventListener('click', function (event) {
      if (event.target === dom.gridModal) closeGrid(true);
    });

    dom.btnNotes.addEventListener('click', toggleNotes);
    dom.btnNotesClose.addEventListener('click', function () {
      closeNotes(true);
    });

    if (dom.btnContrast) {
      dom.btnContrast.addEventListener('click', toggleHighContrast);
    }

    dom.btnFullscreen.addEventListener('click', toggleFullscreen);
    document.addEventListener('fullscreenchange', syncFullscreenButton);

    dom.btnHelp.addEventListener('click', toggleHelp);
    dom.btnHelpClose.addEventListener('click', function () {
      closeHelp(true);
    });
    dom.helpModal.addEventListener('click', function (event) {
      if (event.target === dom.helpModal) closeHelp(true);
    });

    document.addEventListener('keydown', handleKeyDown);

    window.addEventListener('hashchange', function () {
      const idx = resolveIndexFromHash(window.location.hash);
      if (idx !== -1 && idx !== state.currentIndex) {
        goToSlide(idx, { updateHash: false });
      }
    });

    window.addEventListener('resize', function () {
      if (state.gridOpen) {
        updateThumbnailScales();
      }
    });

    if (typeof ResizeObserver === 'function') {
      state.gridResizeObserver = new ResizeObserver(function () {
        if (state.gridOpen) {
          updateThumbnailScales();
        }
      });
      state.gridResizeObserver.observe(dom.gridBoard);
    }

    // Swipe tactile horizontal sur la scène
    dom.stage.addEventListener(
      'touchstart',
      function (event) {
        if (hasBlockingOverlay() || event.touches.length !== 1) return;
        const touch = event.touches[0];
        state.touchStartX = touch.clientX;
        state.touchStartY = touch.clientY;
        state.touchTracking = true;
      },
      { passive: true }
    );

    dom.stage.addEventListener(
      'touchend',
      function (event) {
        if (!state.touchTracking || event.changedTouches.length !== 1) return;
        state.touchTracking = false;
        const touch = event.changedTouches[0];
        const dx = touch.clientX - state.touchStartX;
        const dy = touch.clientY - state.touchStartY;
        if (Math.abs(dx) >= 48 && Math.abs(dx) > Math.abs(dy) * 1.4) {
          if (dx < 0) {
            goToSlide(state.currentIndex + 1, { updateHash: true });
          } else {
            goToSlide(state.currentIndex - 1, { updateHash: true });
          }
        }
      },
      { passive: true }
    );
  }

  function showMissingDataState() {
    dom.stage.innerHTML =
      '<div class="fallback-state">' +
      '<h1>Contenu de présentation indisponible</h1>' +
      '<p>Vérifiez que <code>presentation/slides-content.js</code> et <code>presentation/diagrams.js</code> sont chargés correctement.</p>' +
      '</div>';
    dom.counter.textContent = '0 / 0';
    dom.btnPrev.disabled = true;
    dom.btnNext.disabled = true;
  }

  function init() {
    dom.app = qs('deck-app');
    dom.stage = qs('slide-stage');
    dom.brandHome = qs('brand-home');
    dom.sectionText = qs('section-text');
    dom.counter = qs('slide-counter');
    dom.btnPrev = qs('btn-prev');
    dom.btnNext = qs('btn-next');
    dom.btnToc = qs('btn-toc');
    dom.btnTocClose = qs('btn-toc-close');
    dom.tocBackdrop = qs('toc-backdrop');
    dom.tocDrawer = qs('toc-drawer');
    dom.tocList = qs('toc-list');
    dom.btnGrid = qs('btn-grid');
    dom.btnGridClose = qs('btn-grid-close');
    dom.gridModal = qs('grid-modal');
    dom.gridBoard = qs('grid-board');
    dom.btnNotes = qs('btn-notes');
    dom.btnNotesClose = qs('btn-notes-close');
    dom.notesPanel = qs('notes-panel');
    dom.notesSlideTitle = qs('notes-slide-title');
    dom.notesBody = qs('notes-body');
    dom.btnContrast = qs('btn-contrast');
    dom.btnFullscreen = qs('btn-fullscreen');
    dom.btnHelp = qs('btn-help');
    dom.btnHelpClose = qs('btn-help-close');
    dom.helpModal = qs('help-modal');
    dom.progressTrack = qs('progress-track');
    dom.progressFill = qs('progress-fill');

    if (!document.fullscreenEnabled && dom.btnFullscreen) {
      dom.btnFullscreen.hidden = true;
    }

    state.slides = Array.isArray(window.FIB_SLIDES) ? window.FIB_SLIDES : [];
    state.diagrams = window.FIB_DIAGRAMS && typeof window.FIB_DIAGRAMS === 'object' ? window.FIB_DIAGRAMS : {};

    if (state.slides.length === 0) {
      showMissingDataState();
      return;
    }

    loadInitialTheme();
    renderStage();
    renderToc();
    bindEvents();

    const initialHashIndex = resolveIndexFromHash(window.location.hash);
    const startIndex = initialHashIndex !== -1 ? initialHashIndex : 0;
    goToSlide(startIndex, { updateHash: initialHashIndex === -1 });
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', init);
  } else {
    init();
  }
})();
