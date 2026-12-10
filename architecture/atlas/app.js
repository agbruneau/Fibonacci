(function () {
  "use strict";

  var THEME_STORAGE_KEY = "fibonacci-atlas-theme";
  var SIDEBAR_STORAGE_KEY = "fibonacci-atlas-sidebar";

  var manifest = window.FIBONACCI_ATLAS_MANIFEST || null;

  var dom = {
    shell: document.getElementById("app-shell"),
    sidebar: document.getElementById("sidebar"),
    sidebarBackdrop: document.getElementById("sidebar-backdrop"),
    btnToggleSidebar: document.getElementById("btn-toggle-sidebar"),
    btnBrandHome: document.getElementById("btn-brand-home"),
    btnTopOverview: document.getElementById("btn-top-overview"),
    btnThemeToggle: document.getElementById("btn-theme-toggle"),
    iconThemeSun: document.getElementById("icon-theme-sun"),
    iconThemeMoon: document.getElementById("icon-theme-moon"),
    themeToggleLabel: document.getElementById("theme-toggle-label"),
    brandTitle: document.getElementById("brand-title"),
    metaRevision: document.getElementById("meta-revision"),
    metaDate: document.getElementById("meta-date"),
    heroRevision: document.getElementById("hero-revision"),
    diagramsRev: document.getElementById("diagrams-rev"),
    overviewHeading: document.getElementById("overview-heading"),
    diagramsSectionBadge: document.getElementById("diagrams-section-badge"),
    diagnosticsSectionBadge: document.getElementById("diagnostics-section-badge"),
    sidebarHealthSummary: document.getElementById("sidebar-health-summary"),
    searchInput: document.getElementById("search-input"),
    btnSearchClear: document.getElementById("btn-search-clear"),
    searchKbd: document.getElementById("search-kbd"),
    searchStatus: document.getElementById("search-status"),
    navOverview: document.getElementById("nav-overview"),
    navGroupDiagrams: document.getElementById("nav-group-diagrams"),
    navGroupDiagnostics: document.getElementById("nav-group-diagnostics"),
    navCountDiagrams: document.getElementById("nav-count-diagrams"),
    navCountDiagnostics: document.getElementById("nav-count-diagnostics"),
    navListDiagrams: document.getElementById("nav-list-diagrams"),
    navListDiagnostics: document.getElementById("nav-list-diagnostics"),
    navEmpty: document.getElementById("nav-empty"),
    mainContent: document.getElementById("main-content"),
    errorBanner: document.getElementById("error-banner"),
    overviewView: document.getElementById("overview-view"),
    kpiGrid: document.getElementById("kpi-grid"),
    pillarsGrid: document.getElementById("pillars-grid"),
    diagramsGrid: document.getElementById("diagrams-grid"),
    diagnosticsTbody: document.getElementById("diagnostics-tbody"),
    diagnosticsTfoot: document.getElementById("diagnostics-tfoot"),
    sadGrid: document.getElementById("sad-grid"),
    sadSandboxNote: document.getElementById("sad-sandbox-note"),
    viewerView: document.getElementById("viewer-view"),
    btnViewerBack: document.getElementById("btn-viewer-back"),
    viewerCategory: document.getElementById("viewer-category"),
    viewerTitle: document.getElementById("viewer-title"),
    viewerBadges: document.getElementById("viewer-badges"),
    btnPrevDoc: document.getElementById("btn-prev-doc"),
    btnNextDoc: document.getElementById("btn-next-doc"),
    btnToggleDetails: document.getElementById("btn-toggle-details"),
    viewerDetails: document.getElementById("viewer-details"),
    viewerDescription: document.getElementById("viewer-description"),
    viewerHighlights: document.getElementById("viewer-highlights"),
    linkOpenTab: document.getElementById("link-open-tab"),
    btnFullscreen: document.getElementById("btn-fullscreen"),
    iconFsEnter: document.getElementById("icon-fs-enter"),
    iconFsExit: document.getElementById("icon-fs-exit"),
    fullscreenLabel: document.getElementById("fullscreen-label"),
    viewerLoading: document.getElementById("viewer-loading"),
    viewerFrame: document.getElementById("viewer-frame")
  };

  var state = {
    activeDocId: "overview",
    embed: false,
    theme: "dark",
    sidebarOpen: true,
    detailsOpen: false,
    pseudoFullscreen: false,
    filterQuery: "",
    catalog: [],
    byId: new Map(),
    byFileName: new Map()
  };

  var TYPE_META = {
    architecture: { short: "ARCH", label: "Architecture", dot: "dot-cpu", pill: "pill-cpu" },
    tree: { short: "ARBRE", label: "Carte dépôt", dot: "dot-emerald", pill: "pill-emerald" },
    sequence: { short: "SÉQ", label: "Séquence", dot: "dot-gpu", pill: "pill-gpu" },
    lifecycle: { short: "CYCLE", label: "Cycle de vie", dot: "dot-poly", pill: "pill-poly" },
    dataflow: { short: "FLUX", label: "Flux de données", dot: "dot-cpu", pill: "pill-cpu" }
  };

  var LANG_META = {
    TypeScript: { short: "TS", dot: "dot-poly", pill: "pill-poly" },
    Go: { short: "GO", dot: "dot-cpu", pill: "pill-cpu" }
  };

  function safeStorageGet(key) {
    try {
      return window.localStorage.getItem(key);
    } catch (_err) {
      return null;
    }
  }

  function safeStorageSet(key, value) {
    try {
      window.localStorage.setItem(key, value);
    } catch (_err) {
      // Stockage local indisponible dans un contexte restreint.
    }
  }

  function createEl(tag, className, textContent) {
    var el = document.createElement(tag);
    if (className) {
      el.className = className;
    }
    if (textContent !== undefined && textContent !== null) {
      el.textContent = String(textContent);
    }
    return el;
  }

  function normalizeText(value) {
    return String(value || "")
      .toLowerCase()
      .normalize("NFD")
      .replace(/[\u0300-\u036f]/g, "");
  }

  function extractBaseName(pathValue) {
    var clean = String(pathValue || "").split("?")[0].split("#")[0];
    var parts = clean.split("/");
    return parts[parts.length - 1] || "";
  }

  function isNarrowViewport() {
    return window.matchMedia && window.matchMedia("(max-width: 860px)").matches;
  }

  function readUrlParams() {
    var params = new URLSearchParams(window.location.search);
    return {
      doc: params.get("doc") || "",
      theme: params.get("theme") || "",
      embed: params.get("embed") === "1" || params.get("embed") === "true"
    };
  }

  function resolveInitialTheme(urlTheme, isEmbed) {
    if (urlTheme === "light" || urlTheme === "dark" || urlTheme === "high-contrast") {
      return urlTheme;
    }
    var stored = safeStorageGet(THEME_STORAGE_KEY);
    if (stored === "light" || stored === "dark") {
      return stored;
    }
    if (isEmbed) {
      return "dark";
    }
    if (window.matchMedia && window.matchMedia("(prefers-color-scheme: light)").matches) {
      return "light";
    }
    return "dark";
  }

  function applyTheme(theme, persist) {
    state.theme = theme;
    document.documentElement.dataset.theme = theme;
    var isLight = theme === "light";
    dom.btnThemeToggle.setAttribute("aria-pressed", String(isLight));
    dom.iconThemeSun.classList.toggle("is-hidden", isLight);
    dom.iconThemeMoon.classList.toggle("is-hidden", !isLight);
    dom.themeToggleLabel.textContent = isLight ? "Sombre" : "Clair";
    if (persist) {
      safeStorageSet(THEME_STORAGE_KEY, theme);
    }
  }

  function applySidebar(open, persist) {
    state.sidebarOpen = open;
    dom.shell.dataset.sidebar = open ? "open" : "collapsed";
    dom.btnToggleSidebar.setAttribute("aria-expanded", String(open));
    if (persist && !isNarrowViewport()) {
      safeStorageSet(SIDEBAR_STORAGE_KEY, open ? "open" : "collapsed");
    }
  }

  function applyDetailsDrawer(open) {
    state.detailsOpen = open;
    dom.viewerDetails.classList.toggle("is-hidden", !open);
    dom.btnToggleDetails.setAttribute("aria-expanded", String(open));
  }

  function buildCatalog(data) {
    state.catalog = [];
    state.byId.clear();
    state.byFileName.clear();

    var diagrams = Array.isArray(data.diagrams) ? data.diagrams : [];
    diagrams.forEach(function (d) {
      var entry = {
        id: d.id,
        kind: "diagram",
        item: d,
        searchBlob: normalizeText([
          d.id,
          d.type,
          d.title,
          d.description,
          d.file,
          (d.highlights || []).join(" ")
        ].join(" "))
      };
      state.catalog.push(entry);
      state.byId.set(entry.id, entry);
      state.byFileName.set(extractBaseName(d.file), entry);
    });

    var diagnostics = Array.isArray(data.diagnostics) ? data.diagnostics : [];
    diagnostics.forEach(function (diag) {
      var entry = {
        id: diag.id,
        kind: "diagnostic",
        item: diag,
        searchBlob: normalizeText([
          diag.id,
          diag.scope,
          diag.language,
          diag.title,
          diag.description,
          diag.file,
          diag.topLead
        ].join(" "))
      };
      state.catalog.push(entry);
      state.byId.set(entry.id, entry);
      state.byFileName.set(extractBaseName(diag.file), entry);
    });
  }

  function renderMetadata(data) {
    var shortRev = String(data.revision || "").slice(0, 8) || "—";
    var summary = data.summary || {};

    if (data.title) {
      document.title = data.title;
      dom.overviewHeading.textContent = data.title;
    }
    dom.metaRevision.textContent = shortRev;
    dom.metaRevision.title = "Révision Git : " + (data.revision || "inconnue");
    dom.metaDate.textContent = data.generatedAt || "—";
    dom.heroRevision.textContent = "rév. " + shortRev;
    dom.diagramsRev.textContent = shortRev;

    dom.diagramsSectionBadge.textContent =
      (summary.diagramsCount || 0) + " diagrammes · " + (summary.verifiedCitations || 0) + " citations";
    dom.diagnosticsSectionBadge.textContent =
      (summary.analyzedFiles || 0) + " fichiers · " + (summary.errors || 0) + " erreur · " + (summary.cycles || 0) + " cycle";
    dom.sidebarHealthSummary.textContent =
      (summary.errors || 0) + " erreur · " + (summary.cycles || 0) + " cycle · " + (summary.verifiedCitations || 0) + " citations";
  }

  function renderKpis(data) {
    var summary = data.summary || {};
    var kpis = [
      {
        value: summary.diagramsCount || 0,
        label: "Diagrammes Archify",
        hint: "Showcase · liens drilldown",
        tone: "kpi-value-cpu"
      },
      {
        value: summary.diagnosticsCount || 0,
        label: "Diagnostics statiques",
        hint: "Graphe · étoile · 3D",
        tone: "kpi-value-gpu"
      },
      {
        value: summary.verifiedCitations || 0,
        label: "Citations vérifiées",
        hint: "Ancrées sur le dépôt Git",
        tone: "kpi-value-cpu"
      },
      {
        value: summary.analyzedFiles || 0,
        label: "Fichiers analysés",
        hint: "Go et TypeScript / JS",
        tone: "kpi-value-poly"
      },
      {
        value: summary.errors || 0,
        label: "Erreurs statiques",
        hint: "Aucun défaut bloquant",
        tone: "kpi-value-emerald"
      },
      {
        value: summary.cycles || 0,
        label: "Cycles d'import",
        hint: "Graphes 100 % acycliques",
        tone: "kpi-value-emerald"
      }
    ];

    dom.kpiGrid.textContent = "";
    kpis.forEach(function (kpi) {
      var card = createEl("div", "kpi-card");
      card.appendChild(createEl("span", "kpi-value " + kpi.tone, kpi.value));
      card.appendChild(createEl("span", "kpi-label", kpi.label));
      card.appendChild(createEl("span", "kpi-hint", kpi.hint));
      dom.kpiGrid.appendChild(card);
    });
  }

  function renderPillars(data) {
    var diagMap = new Map();
    (data.diagnostics || []).forEach(function (d) {
      diagMap.set(d.id, d);
    });

    var fibcpu = diagMap.get("fibcpu-go");
    var rootTs = diagMap.get("root-ts");
    var fibgpu = diagMap.get("fibgpu-go");
    var cockpit = diagMap.get("cockpit-go");
    var tests = diagMap.get("tests-go");

    var pillars = [
      {
        name: "FibCPU/",
        badge: "Go",
        pill: "pill-cpu",
        role: "Clean Architecture Go haute performance (Takahashi, Matrix, bigfft récursif, PGO) certifiée jusqu'à F(10B).",
        stats: fibcpu ? fibcpu.analyzedFiles + " fichiers · " + fibcpu.modules + " modules · " + fibcpu.edges + " arêtes" : "",
        docId: "fibcpu-go",
        action: "Voir le diagnostic"
      },
      {
        name: "FibPolyglotte/",
        badge: "Go · Rust · TS · Py",
        pill: "pill-poly",
        role: "Quatre implémentations isolées à 2 seams sans code partagé, unifiées par 549 tests de contrat FIBC v1.",
        stats: rootTs ? "Couvert par TS/JS (" + rootTs.analyzedFiles + " fichiers) et carte dépôt" : "",
        docId: "root-ts",
        action: "Diagnostic TS/JS"
      },
      {
        name: "FibGPU/",
        badge: "Go · C · CUDA",
        pill: "pill-gpu",
        role: "Orchestrateur Go 0 dépendance, protocole Commit-then-Challenge <= 2 Kio et workers FLINT AVX2 / CUDA.",
        stats: fibgpu ? fibgpu.analyzedFiles + " fichiers · " + fibgpu.modules + " modules · " + fibgpu.edges + " arêtes" : "",
        docId: "sequence",
        action: "Voir le protocole"
      },
      {
        name: "cockpit/",
        badge: "Go · React",
        pill: "pill-cpu",
        role: "Interface locale 127.0.0.1 sécurisée (X-Cockpit-Token, os.Root, ordonnanceur 5 verrous, flux SSE).",
        stats: cockpit ? cockpit.analyzedFiles + " fichiers Go · " + cockpit.modules + " modules · " + cockpit.edges + " arêtes" : "",
        docId: "lifecycle",
        action: "Cycle de vie job"
      },
      {
        name: "tests/",
        badge: "0 CU · Parité",
        pill: "pill-emerald",
        role: "Suite consolidée boîte noire vérifiant FIBC v1 en streaming O(1) RAM et sci O(1) sur 11 cibles locales.",
        stats: tests ? tests.analyzedFiles + " fichiers · " + tests.modules + " modules · " + tests.edges + " arête" : "",
        docId: "dataflow",
        action: "Flux FIBC & parité"
      }
    ];

    dom.pillarsGrid.textContent = "";
    pillars.forEach(function (p) {
      var card = createEl("article", "pillar-card");
      var head = createEl("div", "pillar-head");
      head.appendChild(createEl("span", "pillar-name", p.name));
      head.appendChild(createEl("span", "pill " + p.pill, p.badge));
      card.appendChild(head);
      card.appendChild(createEl("p", "pillar-role", p.role));
      if (p.stats) {
        card.appendChild(createEl("div", "pillar-stats mono-num", p.stats));
      }
      var btn = createEl("button", "btn btn-ghost pillar-link", p.action);
      btn.type = "button";
      btn.dataset.openDoc = p.docId;
      card.appendChild(btn);
      dom.pillarsGrid.appendChild(card);
    });
  }

  function renderDiagramCards(data) {
    var diagrams = Array.isArray(data.diagrams) ? data.diagrams : [];
    dom.diagramsGrid.textContent = "";

    diagrams.forEach(function (d) {
      var meta = TYPE_META[d.type] || { short: "DIAG", label: d.type, pill: "pill-cpu" };
      var card = createEl("article", "artifact-card");

      var top = createEl("div", "artifact-card-top");
      top.appendChild(createEl("span", "pill " + meta.pill, meta.label));
      top.appendChild(createEl("span", "pill pill-neutral mono-num", (d.citations || 0) + " citations"));
      card.appendChild(top);

      card.appendChild(createEl("h3", "artifact-card-title", d.title));
      card.appendChild(createEl("p", "artifact-card-desc", d.description));

      if (Array.isArray(d.highlights) && d.highlights.length > 0) {
        var ul = createEl("ul", "highlights-list");
        d.highlights.forEach(function (h) {
          ul.appendChild(createEl("li", "", h));
        });
        card.appendChild(ul);
      }

      var actions = createEl("div", "artifact-card-actions");
      var openBtn = createEl("button", "btn btn-secondary btn-sm", "Ouvrir dans le lecteur");
      openBtn.type = "button";
      openBtn.dataset.openDoc = d.id;
      actions.appendChild(openBtn);

      var extLink = createEl("a", "btn btn-ghost btn-sm", "Onglet");
      extLink.href = d.file;
      extLink.target = "_blank";
      extLink.rel = "noopener noreferrer";
      extLink.title = "Ouvrir " + d.file + " dans un nouvel onglet";
      actions.appendChild(extLink);

      card.appendChild(actions);
      dom.diagramsGrid.appendChild(card);
    });
  }

  function renderDiagnosticsTable(data) {
    var diagnostics = Array.isArray(data.diagnostics) ? data.diagnostics : [];
    dom.diagnosticsTbody.textContent = "";
    dom.diagnosticsTfoot.textContent = "";

    var totals = { files: 0, modules: 0, edges: 0, error: 0, warning: 0, info: 0, total: 0 };

    diagnostics.forEach(function (diag) {
      var f = diag.findings || { total: 0, error: 0, warning: 0, info: 0 };
      totals.files += diag.analyzedFiles || 0;
      totals.modules += diag.modules || 0;
      totals.edges += diag.edges || 0;
      totals.error += f.error || 0;
      totals.warning += f.warning || 0;
      totals.info += f.info || 0;
      totals.total += f.total || 0;

      var langMeta = LANG_META[diag.language] || { pill: "pill-neutral" };
      var tr = document.createElement("tr");

      tr.appendChild(createEl("td", "scope-cell", diag.scope));

      var langTd = document.createElement("td");
      langTd.appendChild(createEl("span", "pill " + langMeta.pill, diag.language));
      tr.appendChild(langTd);

      tr.appendChild(createEl("td", "num", diag.analyzedFiles));
      tr.appendChild(createEl("td", "num", diag.modules));
      tr.appendChild(createEl("td", "num", diag.edges));

      var errTd = createEl("td", "num");
      errTd.appendChild(createEl("span", "pill " + (f.error > 0 ? "pill-rose" : "pill-emerald"), f.error));
      tr.appendChild(errTd);

      var warnTd = createEl("td", "num");
      warnTd.appendChild(createEl("span", "pill " + (f.warning > 0 ? "pill-poly" : "pill-neutral"), f.warning));
      tr.appendChild(warnTd);

      tr.appendChild(createEl("td", "num", f.info));
      tr.appendChild(createEl("td", "lead-cell", diag.topLead || "—"));

      var actionTd = createEl("td", "col-action");
      var btn = createEl("button", "btn btn-secondary btn-sm", "Explorer");
      btn.type = "button";
      btn.dataset.openDoc = diag.id;
      actionTd.appendChild(btn);
      tr.appendChild(actionTd);

      dom.diagnosticsTbody.appendChild(tr);
    });

    var footTr = document.createElement("tr");
    footTr.appendChild(createEl("td", "", "Total (" + diagnostics.length + " périmètres)"));
    footTr.appendChild(createEl("td", "", "—"));
    footTr.appendChild(createEl("td", "num", totals.files));
    footTr.appendChild(createEl("td", "num", totals.modules));
    footTr.appendChild(createEl("td", "num", totals.edges));
    footTr.appendChild(createEl("td", "num", totals.error));
    footTr.appendChild(createEl("td", "num", totals.warning));
    footTr.appendChild(createEl("td", "num", totals.info));
    footTr.appendChild(createEl("td", "", totals.total + " constats au total · 0 erreur · 0 cycle"));
    footTr.appendChild(createEl("td", "col-action", ""));
    dom.diagnosticsTfoot.appendChild(footTr);
  }

  function renderSadDocuments(data) {
    var docs = Array.isArray(data.sadDocuments) ? data.sadDocuments : [];
    var isFileProtocol = window.location.protocol === "file:";
    dom.sadGrid.textContent = "";

    var kindLabel = {
      markdown: { text: "MD", pill: "pill-neutral" },
      pdf: { text: "PDF", pill: "pill-rose" },
      html: { text: "HTML", pill: "pill-gpu" }
    };

    docs.forEach(function (doc) {
      var badge = kindLabel[doc.kind] || { text: String(doc.kind || "DOC").toUpperCase(), pill: "pill-neutral" };
      var repoDisplayPath = "architecture/" + String(doc.path || "").replace(/^\.\.\//, "");

      if (isFileProtocol) {
        var link = createEl("a", "sad-item");
        link.href = doc.path;
        link.target = "_blank";
        link.rel = "noopener noreferrer";

        var top = createEl("div", "sad-item-top");
        top.appendChild(createEl("span", "sad-item-title", doc.title));
        top.appendChild(createEl("span", "pill " + badge.pill + " mono-num", badge.text));
        link.appendChild(top);
        link.appendChild(createEl("span", "sad-item-path mono-num", repoDisplayPath));
        dom.sadGrid.appendChild(link);
      } else {
        var box = createEl("div", "sad-item");
        var boxTop = createEl("div", "sad-item-top");
        boxTop.appendChild(createEl("span", "sad-item-title", doc.title));
        boxTop.appendChild(createEl("span", "pill " + badge.pill + " mono-num", badge.text));
        box.appendChild(boxTop);
        box.appendChild(createEl("span", "sad-item-path mono-num", repoDisplayPath));

        var copyBtn = createEl("button", "btn btn-ghost btn-sm sad-copy-btn", "Copier le chemin");
        copyBtn.type = "button";
        copyBtn.dataset.copyPath = repoDisplayPath;
        box.appendChild(copyBtn);
        dom.sadGrid.appendChild(box);
      }
    });

    if (!isFileProtocol) {
      dom.sadSandboxNote.textContent =
        "En mode Web Cockpit (/architecture-docs/), le serveur confine l'accès en lecture seule au dossier architecture/atlas/ (SEC-FS-01). Ouvrez les documents SAD directement depuis votre copie locale du dépôt ou via architecture/atlas/index.html hors ligne.";
      dom.sadSandboxNote.classList.remove("is-hidden");
    } else {
      dom.sadSandboxNote.classList.add("is-hidden");
    }
  }

  function renderSidebarNav() {
    var query = normalizeText(state.filterQuery.trim());
    dom.navListDiagrams.textContent = "";
    dom.navListDiagnostics.textContent = "";

    var matchedDiagrams = 0;
    var matchedDiagnostics = 0;

    state.catalog.forEach(function (entry) {
      if (query && entry.searchBlob.indexOf(query) === -1) {
        return;
      }

      var li = document.createElement("li");
      var btn = createEl("button", "nav-item");
      btn.type = "button";
      btn.dataset.docId = entry.id;
      if (state.activeDocId === entry.id) {
        btn.setAttribute("aria-current", "page");
      }

      if (entry.kind === "diagram") {
        matchedDiagrams += 1;
        var d = entry.item;
        var meta = TYPE_META[d.type] || { short: "DIAG", dot: "dot-cpu" };
        btn.appendChild(createEl("span", "nav-dot " + meta.dot));
        var textWrap = createEl("span", "nav-item-text");
        textWrap.appendChild(createEl("span", "nav-item-title", d.title));
        textWrap.appendChild(createEl("span", "nav-item-meta mono-num", meta.label + " · " + d.citations + " cit."));
        btn.appendChild(textWrap);
        btn.appendChild(createEl("span", "nav-badge", meta.short));
        li.appendChild(btn);
        dom.navListDiagrams.appendChild(li);
      } else {
        matchedDiagnostics += 1;
        var diag = entry.item;
        var findings = diag.findings || { error: 0, warning: 0, info: 0 };
        var lMeta = LANG_META[diag.language] || { short: "CODE", dot: "dot-neutral" };
        btn.appendChild(createEl("span", "nav-dot " + lMeta.dot));
        var dWrap = createEl("span", "nav-item-text");
        dWrap.appendChild(createEl("span", "nav-item-title", diag.scope));
        dWrap.appendChild(
          createEl(
            "span",
            "nav-item-meta mono-num",
            diag.analyzedFiles + " fich. · " + findings.error + " err · " + findings.warning + " avert."
          )
        );
        btn.appendChild(dWrap);
        btn.appendChild(createEl("span", "nav-badge", lMeta.short));
        li.appendChild(btn);
        dom.navListDiagnostics.appendChild(li);
      }
    });

    dom.navCountDiagrams.textContent = String(matchedDiagrams);
    dom.navCountDiagnostics.textContent = String(matchedDiagnostics);
    dom.navGroupDiagrams.classList.toggle("is-hidden", matchedDiagrams === 0);
    dom.navGroupDiagnostics.classList.toggle("is-hidden", matchedDiagnostics === 0);

    var totalMatched = matchedDiagrams + matchedDiagnostics;
    dom.navEmpty.classList.toggle("is-hidden", totalMatched > 0);
    dom.btnSearchClear.classList.toggle("is-hidden", !query);
    dom.searchKbd.classList.toggle("is-hidden", Boolean(query));

    if (query) {
      dom.searchStatus.textContent =
        totalMatched === 0
          ? "0 artefact trouvé"
          : totalMatched + " artefact" + (totalMatched > 1 ? "s" : "") + " trouvé" + (totalMatched > 1 ? "s" : "");
    } else {
      dom.searchStatus.textContent = "";
    }

    updateActiveNavHighlight();
  }

  function updateActiveNavHighlight() {
    var allButtons = dom.sidebar.querySelectorAll(".nav-item");
    allButtons.forEach(function (btn) {
      if (btn.dataset.docId === state.activeDocId) {
        btn.setAttribute("aria-current", "page");
      } else {
        btn.removeAttribute("aria-current");
      }
    });
  }

  function syncUrlState(docId, replaceOnly) {
    try {
      var url = new URL(window.location.href);
      if (!docId || docId === "overview") {
        url.searchParams.delete("doc");
      } else {
        url.searchParams.set("doc", docId);
      }
      if (replaceOnly) {
        window.history.replaceState({ docId: docId }, "", url.toString());
      } else {
        window.history.pushState({ docId: docId }, "", url.toString());
      }
    } catch (_err) {
      // Certaines configurations file:// peuvent restreindre history API.
    }
  }

  function renderViewerChrome(entry) {
    var isDiagram = entry.kind === "diagram";
    var item = entry.item;

    dom.viewerCategory.textContent = isDiagram ? "Diagrammes Archify" : "Diagnostics Code Analysis";
    dom.viewerTitle.textContent = item.title;
    dom.viewerDescription.textContent = item.description || "";
    dom.linkOpenTab.href = item.file;

    dom.viewerBadges.textContent = "";
    dom.viewerHighlights.textContent = "";

    if (isDiagram) {
      var tMeta = TYPE_META[item.type] || { label: item.type, pill: "pill-cpu" };
      dom.viewerBadges.appendChild(createEl("span", "pill " + tMeta.pill, tMeta.label));
      dom.viewerBadges.appendChild(createEl("span", "pill pill-neutral mono-num", (item.citations || 0) + " citations"));

      (item.highlights || []).forEach(function (h) {
        dom.viewerHighlights.appendChild(createEl("span", "pill pill-neutral", h));
      });
    } else {
      var lMeta = LANG_META[item.language] || { pill: "pill-neutral" };
      var f = item.findings || { error: 0, warning: 0, info: 0 };
      dom.viewerBadges.appendChild(createEl("span", "pill " + lMeta.pill, item.language));
      dom.viewerBadges.appendChild(
        createEl("span", "pill pill-neutral mono-num", item.analyzedFiles + " fich. · " + item.modules + " mod. · " + item.edges + " arêtes")
      );
      dom.viewerBadges.appendChild(
        createEl("span", "pill " + (f.error > 0 ? "pill-rose" : "pill-emerald") + " mono-num", f.error + " err · " + f.warning + " avert.")
      );

      if (item.topLead) {
        dom.viewerHighlights.appendChild(createEl("span", "pill pill-poly", "Piste prioritaire : " + item.topLead));
      }
    }

    var idx = state.catalog.indexOf(entry);
    dom.btnPrevDoc.disabled = idx <= 0;
    dom.btnNextDoc.disabled = idx === -1 || idx >= state.catalog.length - 1;
    dom.viewerFrame.title = item.title;
  }

  function showOverview(options) {
    var opts = options || {};
    state.activeDocId = "overview";
    dom.shell.dataset.mode = "overview";
    dom.overviewView.classList.remove("is-hidden");
    dom.viewerView.classList.add("is-hidden");
    dom.btnTopOverview.classList.add("is-hidden");
    exitFullscreenIfActive();
    applyDetailsDrawer(false);
    updateActiveNavHighlight();

    if (manifest && manifest.title) {
      document.title = manifest.title;
    }
    if (!opts.skipHistory) {
      syncUrlState("overview", Boolean(opts.replace));
    }
    if (isNarrowViewport()) {
      applySidebar(false, false);
    }
  }

  function openDocument(docId, options) {
    var opts = options || {};
    var entry = state.byId.get(docId);
    if (!entry) {
      showOverview(opts);
      return;
    }

    var sameDoc = state.activeDocId === docId && dom.shell.dataset.mode === "viewer";
    state.activeDocId = docId;
    dom.shell.dataset.mode = "viewer";
    dom.overviewView.classList.add("is-hidden");
    dom.viewerView.classList.remove("is-hidden");
    dom.btnTopOverview.classList.remove("is-hidden");

    renderViewerChrome(entry);
    updateActiveNavHighlight();

    if (manifest && manifest.title) {
      document.title = entry.item.title + " — " + manifest.title;
    }

    if (!opts.keepIframeSrc && (!sameDoc || dom.viewerFrame.getAttribute("src") !== entry.item.file)) {
      dom.viewerLoading.classList.remove("is-hidden");
      dom.viewerFrame.src = entry.item.file;
    }

    if (!opts.skipHistory) {
      syncUrlState(docId, Boolean(opts.replace));
    }
    if (isNarrowViewport()) {
      applySidebar(false, false);
    }
  }

  function stepDocument(delta) {
    var current = state.byId.get(state.activeDocId);
    if (!current) {
      return;
    }
    var idx = state.catalog.indexOf(current);
    var nextEntry = state.catalog[idx + delta];
    if (nextEntry) {
      openDocument(nextEntry.id);
    }
  }

  function updateFullscreenUi(active) {
    dom.btnFullscreen.setAttribute("aria-pressed", String(active));
    dom.iconFsEnter.classList.toggle("is-hidden", active);
    dom.iconFsExit.classList.toggle("is-hidden", !active);
    dom.fullscreenLabel.textContent = active ? "Quitter" : "Plein écran";
  }

  function exitFullscreenIfActive() {
    if (document.fullscreenElement) {
      document.exitFullscreen().catch(function () {});
    }
    if (state.pseudoFullscreen) {
      state.pseudoFullscreen = false;
      dom.viewerView.classList.remove("is-pseudo-fullscreen");
      updateFullscreenUi(false);
    }
  }

  function toggleFullscreen() {
    var isNativeActive = document.fullscreenElement === dom.viewerView;
    if (isNativeActive) {
      document.exitFullscreen().catch(function () {});
      return;
    }
    if (state.pseudoFullscreen) {
      state.pseudoFullscreen = false;
      dom.viewerView.classList.remove("is-pseudo-fullscreen");
      updateFullscreenUi(false);
      return;
    }

    if (typeof dom.viewerView.requestFullscreen === "function") {
      dom.viewerView.requestFullscreen().catch(function () {
        state.pseudoFullscreen = true;
        dom.viewerView.classList.add("is-pseudo-fullscreen");
        updateFullscreenUi(true);
      });
    } else {
      state.pseudoFullscreen = true;
      dom.viewerView.classList.add("is-pseudo-fullscreen");
      updateFullscreenUi(true);
    }
  }

  function handleIframeLoad() {
    dom.viewerLoading.classList.add("is-hidden");
    if (dom.shell.dataset.mode !== "viewer") {
      return;
    }
    try {
      var frameHref = dom.viewerFrame.contentWindow.location.pathname || "";
      var baseName = extractBaseName(frameHref);
      var synced = state.byFileName.get(baseName);
      if (synced && synced.id !== state.activeDocId) {
        openDocument(synced.id, { keepIframeSrc: true, replace: true });
      }
    } catch (_err) {
      // Sur file://, la lecture cross-file de contentWindow.location est bloquée par le navigateur.
    }
  }

  function copyText(text, buttonEl) {
    var original = buttonEl.textContent;
    function flashDone() {
      buttonEl.textContent = "Copié";
      window.setTimeout(function () {
        buttonEl.textContent = original;
      }, 1400);
    }
    if (navigator.clipboard && typeof navigator.clipboard.writeText === "function") {
      navigator.clipboard.writeText(text).then(flashDone).catch(function () {
        buttonEl.textContent = text;
      });
    } else {
      buttonEl.textContent = text;
    }
  }

  function bindEvents() {
    dom.btnToggleSidebar.addEventListener("click", function () {
      applySidebar(!state.sidebarOpen, true);
    });

    dom.sidebarBackdrop.addEventListener("click", function () {
      applySidebar(false, false);
    });

    dom.btnBrandHome.addEventListener("click", function () {
      showOverview();
    });

    dom.btnTopOverview.addEventListener("click", function () {
      showOverview();
    });

    dom.btnViewerBack.addEventListener("click", function () {
      showOverview();
    });

    dom.btnThemeToggle.addEventListener("click", function () {
      applyTheme(state.theme === "light" ? "dark" : "light", true);
    });

    dom.btnPrevDoc.addEventListener("click", function () {
      stepDocument(-1);
    });

    dom.btnNextDoc.addEventListener("click", function () {
      stepDocument(1);
    });

    dom.btnToggleDetails.addEventListener("click", function () {
      applyDetailsDrawer(!state.detailsOpen);
    });

    dom.btnFullscreen.addEventListener("click", toggleFullscreen);

    document.addEventListener("fullscreenchange", function () {
      var active = document.fullscreenElement === dom.viewerView;
      if (!active && !state.pseudoFullscreen) {
        updateFullscreenUi(false);
      } else if (active) {
        updateFullscreenUi(true);
      }
    });

    dom.viewerFrame.addEventListener("load", handleIframeLoad);

    dom.searchInput.addEventListener("input", function () {
      state.filterQuery = dom.searchInput.value;
      renderSidebarNav();
    });

    dom.btnSearchClear.addEventListener("click", function () {
      state.filterQuery = "";
      dom.searchInput.value = "";
      renderSidebarNav();
      dom.searchInput.focus();
    });

    dom.sidebar.addEventListener("click", function (event) {
      var btn = event.target.closest("[data-doc-id]");
      if (!btn) {
        return;
      }
      var id = btn.dataset.docId;
      if (id === "overview") {
        showOverview();
      } else {
        openDocument(id);
      }
    });

    dom.overviewView.addEventListener("click", function (event) {
      var docBtn = event.target.closest("[data-open-doc]");
      if (docBtn) {
        openDocument(docBtn.dataset.openDoc);
        return;
      }
      var copyBtn = event.target.closest("[data-copy-path]");
      if (copyBtn) {
        copyText(copyBtn.dataset.copyPath, copyBtn);
      }
    });

    window.addEventListener("popstate", function () {
      var params = readUrlParams();
      if (params.doc && state.byId.has(params.doc)) {
        openDocument(params.doc, { skipHistory: true });
      } else {
        showOverview({ skipHistory: true });
      }
    });

    document.addEventListener("keydown", function (event) {
      var tag = event.target && event.target.tagName ? event.target.tagName.toLowerCase() : "";
      var isEditable = tag === "input" || tag === "textarea" || (event.target && event.target.isContentEditable);

      if (event.key === "/" && !isEditable && !event.ctrlKey && !event.metaKey && !event.altKey) {
        event.preventDefault();
        if (!state.sidebarOpen) {
          applySidebar(true, false);
        }
        dom.searchInput.focus();
        dom.searchInput.select();
        return;
      }

      if (event.key === "[" && !isEditable && !event.ctrlKey && !event.metaKey && !event.altKey) {
        event.preventDefault();
        applySidebar(!state.sidebarOpen, true);
        return;
      }

      if (event.key === "Escape") {
        if (state.pseudoFullscreen) {
          exitFullscreenIfActive();
          return;
        }
        if (document.activeElement === dom.searchInput && state.filterQuery) {
          state.filterQuery = "";
          dom.searchInput.value = "";
          renderSidebarNav();
          return;
        }
        if (isNarrowViewport() && state.sidebarOpen) {
          applySidebar(false, false);
        }
      }
    });

    if (window.matchMedia) {
      var colorSchemeQuery = window.matchMedia("(prefers-color-scheme: light)");
      var onSchemeChange = function (e) {
        var params = readUrlParams();
        if (params.theme || safeStorageGet(THEME_STORAGE_KEY)) {
          return;
        }
        applyTheme(e.matches ? "light" : "dark", false);
      };
      if (typeof colorSchemeQuery.addEventListener === "function") {
        colorSchemeQuery.addEventListener("change", onSchemeChange);
      }
    }
  }

  function init() {
    var params = readUrlParams();
    state.embed = params.embed;
    document.documentElement.dataset.embed = params.embed ? "true" : "false";

    applyTheme(resolveInitialTheme(params.theme, params.embed), false);

    var savedSidebar = safeStorageGet(SIDEBAR_STORAGE_KEY);
    var defaultSidebarOpen = isNarrowViewport() ? false : savedSidebar !== "collapsed";
    if (params.embed && params.doc && !savedSidebar) {
      defaultSidebarOpen = false;
    }
    applySidebar(defaultSidebarOpen, false);

    if (!manifest) {
      dom.errorBanner.classList.remove("is-hidden");
      dom.overviewView.classList.add("is-hidden");
      return;
    }

    buildCatalog(manifest);
    renderMetadata(manifest);
    renderKpis(manifest);
    renderPillars(manifest);
    renderDiagramCards(manifest);
    renderDiagnosticsTable(manifest);
    renderSadDocuments(manifest);
    renderSidebarNav();
    bindEvents();

    if (params.doc && state.byId.has(params.doc)) {
      openDocument(params.doc, { replace: true });
    } else {
      showOverview({ replace: true });
    }
  }

  init();
})();
