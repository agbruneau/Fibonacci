// @ts-check

/** @typedef {import('./verifier.d.ts').CertVerifyResult} CertVerifyResult */
/** @typedef {import('./verifier.d.ts').CompareCertsResult} CompareCertsResult */
/** @typedef {import('./verifier.d.ts').FrameVerifyResult} FrameVerifyResult */
/** @typedef {import('./verifier.d.ts').MerkleProof} MerkleProof */
/** @typedef {import('./verifier.d.ts').WasmPushAck} WasmPushAck */

const STREAM_CHUNK_BYTES = 16 * 1024 * 1024;
const MAX_CERT_FILE_BYTES = 6144;
const THEME_STORAGE_KEY = 'titancert-verifier-theme';

/**
 * @template {HTMLElement} T
 * @param {string} id
 * @returns {T}
 */
function requireEl(id) {
  const el = document.getElementById(id);
  if (!el) {
    throw new Error(`Missing required element #${id}`);
  }
  return /** @type {T} */ (el);
}

/**
 * @param {string} text
 * @param {'ok' | 'warn' | 'danger' | 'info'} variant
 * @param {string} [testId]
 * @returns {HTMLSpanElement}
 */
function makeBadge(text, variant, testId) {
  const span = document.createElement('span');
  span.className = `badge badge-${variant}`;
  span.textContent = text;
  if (testId) {
    span.dataset.testid = testId;
  }
  return span;
}

/**
 * @param {Array<[string, string | undefined]>} rows
 * @returns {HTMLTableElement}
 */
function makeKVTable(rows) {
  const table = document.createElement('table');
  table.className = 'kv-table';
  const tbody = document.createElement('tbody');
  for (const [label, value] of rows) {
    if (value === undefined || value === '') {
      continue;
    }
    const tr = document.createElement('tr');
    const th = document.createElement('th');
    th.textContent = label;
    const td = document.createElement('td');
    td.textContent = value;
    tr.append(th, td);
    tbody.append(tr);
  }
  table.append(tbody);
  return table;
}

/**
 * @param {MerkleProof} proof
 * @returns {HTMLDivElement}
 */
function makeMerkleProofBox(proof) {
  const box = document.createElement('div');
  box.className = 'merkle-box';
  box.dataset.testid = 'merkle-proof-box';

  const heading = document.createElement('h3');
  heading.textContent = `RFC 6962 Merkle Proof (Chunk ${proof.chunk_index} / ${proof.total_chunks})`;
  box.append(heading);

  const sibSummary = proof.siblings.length === 0
    ? 'none (single-chunk tree)'
    : proof.siblings.map((s, i) => `[${i}:${s.side}] ${s.hash}`).join('\n');

  box.append(makeKVTable([
    ['Chunk Bytes', proof.chunk_bytes],
    ['Chunk Length', proof.chunk_len],
    ['Leaf SHA-256', proof.leaf_sha256],
    ['Root SHA-256', proof.root_sha256],
    ['Siblings', sibSummary],
    ['Proof Verified', String(proof.verified)],
  ]));
  return box;
}

/**
 * @param {HTMLElement} container
 * @param {CertVerifyResult} res
 */
function renderCertResult(container, res) {
  container.replaceChildren();
  container.hidden = false;

  const header = document.createElement('div');
  header.className = 'result-header';
  header.append(makeBadge(res.status, res.ok ? 'warn' : 'danger', 'cert-status-badge'));
  if (res.sequence) {
    header.append(makeBadge(`Sequence: ${res.sequence}`, 'info', 'cert-sequence-badge'));
  }
  if (typeof res.lucas_identity_ok === 'boolean') {
    header.append(makeBadge(
      res.lucas_identity_ok ? 'Pell Identity OK' : 'Pell Identity FAIL',
      res.lucas_identity_ok ? 'ok' : 'danger',
      'cert-pell-badge',
    ));
  }
  if (res.ed25519_verified) {
    header.append(makeBadge('Ed25519 Verified', 'ok', 'cert-ed25519-badge'));
  }
  container.append(header);

  if (!res.ok) {
    const errBox = document.createElement('div');
    errBox.className = 'error-box';
    errBox.dataset.testid = 'cert-error';
    errBox.textContent = res.error ?? 'Certificate verification failed';
    container.append(errBox);
    return;
  }

  if (res.notice) {
    const notice = document.createElement('div');
    notice.className = 'notice-box';
    notice.textContent = res.notice;
    container.append(notice);
  }

  container.append(makeKVTable([
    ['Cert Version', res.cert_version],
    ['Sequence', res.sequence],
    ['Engine / Regime', `${res.engine ?? ''} / ${res.regime ?? ''}`],
    ['Index N', res.n],
    ['Fibonacci Bitlen / Limbs', res.bitlen ? `${res.bitlen} bits / ${res.limbs ?? ''} limbs` : undefined],
    ['Fibonacci Sci', res.sci],
    ['FIBC SHA-256', res.fibc_sha256],
    ['Boundary SHA-256', res.boundary_sha256],
    ['Lucas Bitlen / Limbs', res.lucas_bitlen ? `${res.lucas_bitlen} bits / ${res.lucas_limbs ?? ''} limbs` : undefined],
    ['Lucas Sci', res.lucas_sci],
    ['LUCC SHA-256', res.lucc_sha256],
    ['Lucas Boundary SHA-256', res.lucas_boundary_sha256],
    ['Merkle Chunk Bytes', res.merkle_chunk_bytes],
    ['Merkle Root SHA-256', res.merkle_root_sha256],
    ['Lucas Merkle Root SHA-256', res.lucas_merkle_root_sha256],
    ['Challenge Primes', res.challenge_primes_count !== undefined ? String(res.challenge_primes_count) : undefined],
    ['Cassini / M1-M2 StepMod', `${String(res.parent_cassini_ok)} / ${String(res.step_mod_ok)}`],
    ['Cert SHA-256', res.cert_sha256],
    ['Ed25519 Pubkey', res.ed25519_pubkey],
  ]));
}

/**
 * @param {HTMLElement} container
 * @param {FrameVerifyResult} res
 */
function renderFrameResult(container, res) {
  container.replaceChildren();
  container.hidden = false;

  const header = document.createElement('div');
  header.className = 'result-header';
  header.append(makeBadge(res.status, res.ok ? 'ok' : 'danger', 'frame-status-badge'));
  if (res.sequence) {
    header.append(makeBadge(`Sequence: ${res.sequence}`, 'info', 'frame-sequence-badge'));
  }
  if (typeof res.lucas_identity_ok === 'boolean') {
    header.append(makeBadge(
      res.lucas_identity_ok ? 'Pell Identity OK' : 'Pell Identity FAIL',
      res.lucas_identity_ok ? 'ok' : 'danger',
      'frame-pell-badge',
    ));
  }
  if (res.merkle_verified) {
    header.append(makeBadge('Merkle Root Verified', 'ok', 'frame-merkle-badge'));
  }
  container.append(header);

  if (!res.ok) {
    const errBox = document.createElement('div');
    errBox.className = 'error-box';
    errBox.dataset.testid = 'frame-error';
    errBox.textContent = res.error ?? 'Binary frame verification failed';
    container.append(errBox);
    return;
  }

  container.append(makeKVTable([
    ['Target Kind', res.target_kind],
    ['Sequence', res.sequence],
    ['Frames Verified', res.items !== undefined ? String(res.items) : undefined],
    ['Index N', res.n],
    ['Bytes Streamed', res.bytes_processed],
    ['Challenge Primes', res.challenge_primes_count !== undefined ? String(res.challenge_primes_count) : undefined],
    ['Fibonacci Bitlen / Limbs', res.bitlen ? `${res.bitlen} bits / ${res.limbs ?? ''} limbs` : undefined],
    ['Fibonacci Sci', res.sci],
    ['FIBC SHA-256', res.fibc_sha256],
    ['Boundary SHA-256', res.boundary_sha256],
    ['Lucas Bitlen / Limbs', res.lucas_bitlen ? `${res.lucas_bitlen} bits / ${res.lucas_limbs ?? ''} limbs` : undefined],
    ['Lucas Sci', res.lucas_sci],
    ['LUCC SHA-256', res.lucc_sha256],
    ['Lucas Boundary SHA-256', res.lucas_boundary_sha256],
    ['Merkle Root SHA-256', res.merkle_root_sha256],
    ['Lucas Merkle Root SHA-256', res.lucas_merkle_root_sha256],
  ]));

  if (res.merkle_proof) {
    container.append(makeMerkleProofBox(res.merkle_proof));
  } else if (res.merkle_proof_omitted_reason) {
    const notice = document.createElement('div');
    notice.className = 'notice-box';
    notice.dataset.testid = 'merkle-proof-omitted-notice';
    notice.textContent = res.merkle_proof_omitted_reason;
    container.append(notice);
  }
}

/**
 * @param {HTMLElement} container
 * @param {CompareCertsResult} res
 */
function renderCompareResult(container, res) {
  container.replaceChildren();
  container.hidden = false;

  const header = document.createElement('div');
  header.className = 'result-header';
  const label = res.match ? 'CERT_COMPARE: MATCH' : (res.status === 'CERT_COMPARE_MISMATCH' ? 'CERT_COMPARE: MISMATCH' : res.status);
  header.append(makeBadge(label, res.match ? 'ok' : 'danger', 'compare-status-badge'));
  if (res.sequence) {
    header.append(makeBadge(`Sequence: ${res.sequence}`, 'info', 'compare-sequence-badge'));
  }
  container.append(header);

  if (res.error) {
    const errBox = document.createElement('div');
    errBox.className = 'error-box';
    errBox.dataset.testid = 'compare-error';
    errBox.textContent = res.error;
    container.append(errBox);
    return;
  }

  container.append(makeKVTable([
    ['Engines', `${res.engine_left ?? ''} vs ${res.engine_right ?? ''}`],
    ['Index N', res.n],
    ['Sequence', res.sequence],
    ['Shared Challenge Primes', res.shared_challenge_primes !== undefined ? String(res.shared_challenge_primes) : undefined],
  ]));

  if (res.diffs && res.diffs.length > 0) {
    const diffHeading = document.createElement('h3');
    diffHeading.textContent = `Discrepancies (${res.diffs.length})`;
    container.append(diffHeading);
    /** @type {Array<[string, string]>} */
    const diffRows = res.diffs.map((d) => [d.field, `left=${d.left} | right=${d.right}`]);
    container.append(makeKVTable(diffRows));
  }
}

/**
 * @returns {Promise<void>}
 */
async function bootWasmVerifier() {
  const statusEl = requireEl('wasm-status');
  if (typeof window.Go !== 'function') {
    statusEl.textContent = 'WASM: wasm_exec.js missing';
    statusEl.className = 'badge badge-danger';
    return;
  }
  const go = new window.Go();
  const resp = await fetch('./titancert.wasm', { credentials: 'omit' });
  if (!resp.ok) {
    throw new Error(`Failed to fetch titancert.wasm (HTTP ${resp.status})`);
  }

  /** @type {WebAssembly.WebAssemblyInstantiatedSource} */
  let instantiated;
  if (typeof WebAssembly.instantiateStreaming === 'function' && resp.headers.get('content-type')?.includes('application/wasm')) {
    instantiated = await WebAssembly.instantiateStreaming(resp, go.importObject);
  } else {
    const buf = await resp.arrayBuffer();
    instantiated = await WebAssembly.instantiate(buf, go.importObject);
  }
  void go.run(instantiated.instance);

  for (let i = 0; i < 100 && !window.__titancertWasmReady; i++) {
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
  if (!window.__titancertWasmReady) {
    throw new Error('WASM runtime did not signal readiness');
  }
  statusEl.textContent = 'WASM: Ready · 100% Local Offline';
  statusEl.className = 'badge badge-ok';
  requireEl('cert-verify-btn').removeAttribute('disabled');
  requireEl('frame-verify-btn').removeAttribute('disabled');
  requireEl('compare-btn').removeAttribute('disabled');
}

/**
 * @param {File} file
 * @param {string} expectedKind
 * @param {number} merkleChunkBytes
 * @param {string} expectedRootHex
 * @param {number} challengePrimes
 * @param {(bytesDone: number, bytesTotal: number) => void} onProgress
 * @returns {Promise<FrameVerifyResult>}
 */
async function streamVerifyFile(file, expectedKind, merkleChunkBytes, expectedRootHex, challengePrimes, onProgress) {
  if (typeof window.newFrameVerifier !== 'function') {
    return { ok: false, status: 'VERIFICATION_FAILED', error: 'WASM module not initialized' };
  }
  const handle = window.newFrameVerifier(expectedKind, merkleChunkBytes, expectedRootHex);
  if (!handle.ok || !handle.pushChunk || !handle.finish) {
    return { ok: false, status: 'VERIFICATION_FAILED', error: handle.error ?? 'Failed to create verifier' };
  }
  try {
    let offset = 0;
    const total = file.size;
    while (offset < total) {
      const end = Math.min(offset + STREAM_CHUNK_BYTES, total);
      const slice = file.slice(offset, end);
      const buffer = await slice.arrayBuffer();
      const ackRaw = handle.pushChunk(new Uint8Array(buffer));
      /** @type {WasmPushAck} */
      const ack = JSON.parse(ackRaw);
      if (!ack.ok) {
        return {
          ok: false,
          status: 'VERIFICATION_FAILED',
          error: ack.error ?? 'Stream chunk rejected',
          bytes_processed: String(offset),
        };
      }
      offset = end;
      onProgress(offset, total);
    }
    const finalRaw = handle.finish(challengePrimes);
    return /** @type {FrameVerifyResult} */ (JSON.parse(finalRaw));
  } finally {
    handle.dispose?.();
  }
}

/**
 * @param {HTMLInputElement} input
 * @param {HTMLTextAreaElement} target
 */
function bindCertFileReader(input, target) {
  input.addEventListener('change', async () => {
    const file = input.files?.[0];
    if (!file) {
      return;
    }
    if (file.size > MAX_CERT_FILE_BYTES) {
      target.value = await file.slice(0, MAX_CERT_FILE_BYTES + 64).text();
      return;
    }
    target.value = await file.text();
  });
}

function setupThemeToggle() {
  const btn = requireEl('theme-toggle');
  const syncLabel = () => {
    const isHC = document.documentElement.dataset.theme === 'high-contrast';
    btn.setAttribute('aria-pressed', String(isHC));
    btn.textContent = isHC ? 'Dark Theme' : 'High Contrast';
  };
  syncLabel();
  btn.addEventListener('click', () => {
    const next = document.documentElement.dataset.theme === 'high-contrast' ? 'dark' : 'high-contrast';
    document.documentElement.dataset.theme = next;
    try {
      window.localStorage.setItem(THEME_STORAGE_KEY, next);
    } catch {
      // Ignore restricted storage contexts.
    }
    syncLabel();
  });
}

function setupTabs() {
  /** @type {Array<[string, string]>} */
  const pairs = [
    ['tab-cert', 'panel-cert'],
    ['tab-frame', 'panel-frame'],
    ['tab-compare', 'panel-compare'],
  ];
  for (const [tabId, panelId] of pairs) {
    const btn = requireEl(tabId);
    btn.addEventListener('click', () => {
      for (const [otherTab, otherPanel] of pairs) {
        const active = otherTab === tabId;
        const tabEl = requireEl(otherTab);
        const panelEl = requireEl(otherPanel);
        tabEl.classList.toggle('active', active);
        tabEl.setAttribute('aria-selected', String(active));
        panelEl.hidden = !active;
      }
      requireEl(panelId).hidden = false;
    });
  }
}

/**
 * @param {HTMLElement} zone
 * @param {(file: File) => void} onFile
 */
function setupDropzone(zone, onFile) {
  zone.addEventListener('dragover', (ev) => {
    ev.preventDefault();
    zone.classList.add('dragover');
  });
  zone.addEventListener('dragleave', () => {
    zone.classList.remove('dragover');
  });
  zone.addEventListener('drop', (ev) => {
    ev.preventDefault();
    zone.classList.remove('dragover');
    const file = ev.dataTransfer?.files?.[0];
    if (file) {
      onFile(file);
    }
  });
}

function wireUI() {
  setupThemeToggle();
  setupTabs();

  /** @type {HTMLInputElement} */
  const certFileInput = requireEl('cert-file-input');
  /** @type {HTMLTextAreaElement} */
  const certJSONInput = requireEl('cert-json-input');
  /** @type {HTMLInputElement} */
  const certPubkeyInput = requireEl('cert-pubkey-input');
  /** @type {HTMLInputElement} */
  const certRequireEd = requireEl('cert-require-ed25519');
  const certResult = requireEl('cert-result');

  bindCertFileReader(certFileInput, certJSONInput);
  setupDropzone(requireEl('cert-dropzone'), async (file) => {
    certJSONInput.value = await file.slice(0, MAX_CERT_FILE_BYTES + 64).text();
  });

  requireEl('cert-verify-btn').addEventListener('click', () => {
    if (typeof window.verifyCertJSON !== 'function') {
      return;
    }
    const raw = window.verifyCertJSON(certJSONInput.value, certPubkeyInput.value, certRequireEd.checked);
    renderCertResult(certResult, /** @type {CertVerifyResult} */ (JSON.parse(raw)));
  });

  requireEl('cert-clear-btn').addEventListener('click', () => {
    certFileInput.value = '';
    certJSONInput.value = '';
    certPubkeyInput.value = '';
    certRequireEd.checked = false;
    certResult.hidden = true;
    certResult.replaceChildren();
  });

  /** @type {HTMLInputElement} */
  const frameFileInput = requireEl('frame-file-input');
  /** @type {HTMLSelectElement} */
  const frameKindSelect = requireEl('frame-kind-select');
  /** @type {HTMLInputElement} */
  const framePrimesInput = requireEl('frame-primes-input');
  /** @type {HTMLSelectElement} */
  const frameMerkleSelect = requireEl('frame-merkle-chunk-select');
  /** @type {HTMLInputElement} */
  const frameMerkleRoot = requireEl('frame-merkle-root-input');
  const frameProgressWrap = requireEl('frame-progress-wrap');
  /** @type {HTMLProgressElement} */
  const frameProgress = requireEl('frame-progress');
  const frameProgressText = requireEl('frame-progress-text');
  const frameResult = requireEl('frame-result');

  /** @type {File | null} */
  let selectedFrameFile = null;
  frameFileInput.addEventListener('change', () => {
    selectedFrameFile = frameFileInput.files?.[0] ?? null;
  });
  setupDropzone(requireEl('frame-dropzone'), (file) => {
    selectedFrameFile = file;
  });

  requireEl('frame-verify-btn').addEventListener('click', async () => {
    const file = selectedFrameFile ?? frameFileInput.files?.[0] ?? null;
    if (!file) {
      renderFrameResult(frameResult, { ok: false, status: 'VERIFICATION_FAILED', error: 'Select a .fibc or .lucc file first' });
      return;
    }
    const primes = Number.parseInt(framePrimesInput.value, 10) || 16;
    const merkleChunk = Number.parseInt(frameMerkleSelect.value, 10) || 0;
    frameProgressWrap.hidden = false;
    frameProgress.value = 0;
    frameProgressText.textContent = `0 / ${file.size} B`;

    const res = await streamVerifyFile(
      file,
      frameKindSelect.value,
      merkleChunk,
      frameMerkleRoot.value,
      primes,
      (done, total) => {
        const pct = total > 0 ? Math.round((done / total) * 100) : 100;
        frameProgress.value = pct;
        frameProgressText.textContent = `${done} / ${total} B (${pct}%)`;
      },
    );
    renderFrameResult(frameResult, res);
  });

  requireEl('frame-clear-btn').addEventListener('click', () => {
    selectedFrameFile = null;
    frameFileInput.value = '';
    frameMerkleRoot.value = '';
    frameProgressWrap.hidden = true;
    frameResult.hidden = true;
    frameResult.replaceChildren();
  });

  /** @type {HTMLInputElement} */
  const cmpAFile = requireEl('compare-a-file');
  /** @type {HTMLTextAreaElement} */
  const cmpAInput = requireEl('compare-a-input');
  /** @type {HTMLInputElement} */
  const cmpBFile = requireEl('compare-b-file');
  /** @type {HTMLTextAreaElement} */
  const cmpBInput = requireEl('compare-b-input');
  const cmpResult = requireEl('compare-result');

  bindCertFileReader(cmpAFile, cmpAInput);
  bindCertFileReader(cmpBFile, cmpBInput);

  requireEl('compare-btn').addEventListener('click', () => {
    if (typeof window.compareCertsJSON !== 'function') {
      return;
    }
    const raw = window.compareCertsJSON(cmpAInput.value, cmpBInput.value);
    renderCompareResult(cmpResult, /** @type {CompareCertsResult} */ (JSON.parse(raw)));
  });

  requireEl('compare-clear-btn').addEventListener('click', () => {
    cmpAFile.value = '';
    cmpBFile.value = '';
    cmpAInput.value = '';
    cmpBInput.value = '';
    cmpResult.hidden = true;
    cmpResult.replaceChildren();
  });
}

wireUI();
bootWasmVerifier().catch((err) => {
  const statusEl = document.getElementById('wasm-status');
  if (statusEl) {
    statusEl.textContent = `WASM Error: ${err instanceof Error ? err.message : String(err)}`;
    statusEl.className = 'badge badge-danger';
  }
});
