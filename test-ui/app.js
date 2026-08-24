/**
 * Pipeline Test Console — Application Logic
 *
 * Flow:
 *  1. POST /upload → get pre-signed URL + image_id
 *  2. PUT file to pre-signed S3 URL
 *  3. S3 event → SQS → Orchestrator → Step Functions
 *  4. (Simulated wait) — poll not possible without extra API,
 *     so we animate the steps on a timer and then show
 *     CloudFront links the user can check manually.
 */

// ─── DOM refs ──────────────────────────────────────
const $ = (id) => document.getElementById(id);

const apiInput       = $('api-endpoint');
const cfInput        = $('cf-domain');
const btnSave        = $('btn-save-config');
const dropzone       = $('dropzone');
const fileInput      = $('file-input');
const filePreview    = $('file-preview');
const previewImg     = $('preview-img');
const fileName       = $('file-name');
const fileSize       = $('file-size');
const btnRemove      = $('btn-remove');
const btnUpload      = $('btn-upload');
const pipelineBadge  = $('pipeline-badge');
const resultsEl      = $('results');
const resultsGrid    = $('results-grid');
const resultsMeta    = $('results-meta');
const logToggle      = $('log-toggle');
const logBody        = $('log-body');
const logContent     = $('log-content');
const btnClearLog    = $('btn-clear-log');
const uploadFill     = $('upload-progress-fill');
const uploadText     = $('upload-progress-text');

// ─── State ─────────────────────────────────────────
let selectedFile = null;

const STEP_IDS = ['presign', 'upload', 'queue', 'validate', 'process', 'store', 'done'];

// ─── Config persistence ────────────────────────────
function loadConfig() {
  const saved = localStorage.getItem('pipeline-config');
  if (saved) {
    try {
      const cfg = JSON.parse(saved);
      apiInput.value = cfg.api || '';
      cfInput.value  = cfg.cf  || '';
    } catch {}
  }
}

function saveConfig() {
  const cfg = { api: apiInput.value.trim(), cf: cfInput.value.trim() };
  localStorage.setItem('pipeline-config', JSON.stringify(cfg));
  toast('Config saved', 'success');
}

loadConfig();
btnSave.addEventListener('click', saveConfig);

// ─── Logging ───────────────────────────────────────
function log(label, data) {
  const ts = new Date().toLocaleTimeString();
  let text = `[${ts}] ${label}`;
  if (data !== undefined) {
    text += '\n' + (typeof data === 'string' ? data : JSON.stringify(data, null, 2));
  }
  logContent.textContent += text + '\n\n';
  logContent.scrollTop = logContent.scrollHeight;
}

logToggle.addEventListener('click', () => logBody.classList.toggle('hidden'));
btnClearLog.addEventListener('click', () => { logContent.textContent = ''; });

// ─── Toasts ────────────────────────────────────────
function toast(msg, type = 'info') {
  const el = document.createElement('div');
  el.className = `toast ${type}`;
  el.textContent = msg;
  $('toast-container').appendChild(el);
  setTimeout(() => { el.classList.add('fadeout'); setTimeout(() => el.remove(), 300); }, 4000);
}

// ─── File Selection ────────────────────────────────
function handleFile(file) {
  if (!file) return;
  const allowed = ['image/jpeg','image/png','image/webp','image/gif'];
  if (!allowed.includes(file.type)) {
    toast('Unsupported file type — use JPEG, PNG, WebP, or GIF', 'error');
    return;
  }
  selectedFile = file;
  const reader = new FileReader();
  reader.onload = (e) => { previewImg.src = e.target.result; };
  reader.readAsDataURL(file);

  fileName.textContent = file.name;
  fileSize.textContent = formatBytes(file.size);
  filePreview.classList.remove('hidden');
  dropzone.classList.add('hidden');
  btnUpload.disabled = false;
}

function clearFile() {
  selectedFile = null;
  fileInput.value = '';
  filePreview.classList.add('hidden');
  dropzone.classList.remove('hidden');
  btnUpload.disabled = true;
}

function formatBytes(bytes) {
  if (bytes < 1024) return bytes + ' B';
  if (bytes < 1048576) return (bytes / 1024).toFixed(1) + ' KB';
  return (bytes / 1048576).toFixed(2) + ' MB';
}

dropzone.addEventListener('click', () => fileInput.click());
fileInput.addEventListener('change', (e) => handleFile(e.target.files[0]));
btnRemove.addEventListener('click', clearFile);

// Drag & drop
dropzone.addEventListener('dragover', (e) => { e.preventDefault(); dropzone.classList.add('drag-over'); });
dropzone.addEventListener('dragleave', () => dropzone.classList.remove('drag-over'));
dropzone.addEventListener('drop', (e) => {
  e.preventDefault();
  dropzone.classList.remove('drag-over');
  handleFile(e.dataTransfer.files[0]);
});

// ─── Pipeline UI helpers ───────────────────────────
function resetPipeline() {
  STEP_IDS.forEach(id => {
    const stepEl = $(`step-${id}`);
    stepEl.classList.remove('active', 'done', 'error');
  });
  // Hide details
  document.querySelectorAll('.step-detail, .step-progress').forEach(el => el.classList.add('hidden'));
  resultsEl.classList.add('hidden');
  setBadge('idle');
}

function setStep(id, state) {
  const el = $(`step-${id}`);
  el.classList.remove('active', 'done', 'error');
  if (state) el.classList.add(state);
}

function setBadge(state) {
  pipelineBadge.classList.remove('badge-idle', 'badge-running', 'badge-done', 'badge-error');
  switch (state) {
    case 'running':
      pipelineBadge.classList.add('badge-running');
      pipelineBadge.textContent = 'Running';
      break;
    case 'done':
      pipelineBadge.classList.add('badge-done');
      pipelineBadge.textContent = 'Complete';
      break;
    case 'error':
      pipelineBadge.classList.add('badge-error');
      pipelineBadge.textContent = 'Failed';
      break;
    default:
      pipelineBadge.classList.add('badge-idle');
      pipelineBadge.textContent = 'Idle';
  }
}

function showDetail(stepId, text) {
  let detail = $(`detail-${stepId}`);
  if (!detail) {
    // Create one dynamically
    detail = document.createElement('div');
    detail.className = 'step-detail';
    detail.id = `detail-${stepId}`;
    $(`step-${stepId}`).querySelector('.step-body').appendChild(detail);
  }
  detail.textContent = text;
  detail.classList.remove('hidden');
}

function sleep(ms) { return new Promise(r => setTimeout(r, ms)); }

// ─── Upload & Pipeline ─────────────────────────────
btnUpload.addEventListener('click', runPipeline);

async function runPipeline() {
  const apiBase = apiInput.value.trim().replace(/\/$/, '');
  const cfDomain = cfInput.value.trim().replace(/\/$/, '');

  if (!apiBase) { toast('Set the API Endpoint in the config bar', 'error'); return; }
  if (!selectedFile) return;

  resetPipeline();
  setBadge('running');
  btnUpload.disabled = true;

  try {
    // ── Step 1: Pre-sign ──────────────────────────
    setStep('presign', 'active');
    log('→ POST /upload', { filename: selectedFile.name, content_type: selectedFile.type });

    const presignRes = await fetch(`${apiBase}/upload`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        filename: selectedFile.name,
        content_type: selectedFile.type
      })
    });

    if (!presignRes.ok) {
      const errText = await presignRes.text();
      throw new Error(`Pre-sign failed (${presignRes.status}): ${errText}`);
    }

    const presignData = await presignRes.json();
    log('← Pre-sign response', presignData);
    showDetail('presign', `Image ID: ${presignData.image_id}\nS3 Key:   ${presignData.key}`);
    setStep('presign', 'done');

    // ── Step 2: Upload to S3 ──────────────────────
    setStep('upload', 'active');
    $('progress-upload').classList.remove('hidden');
    log('→ PUT to S3 pre-signed URL');

    await uploadFileToS3(presignData.upload_url, selectedFile);

    setStep('upload', 'done');
    log('← Upload complete');
    toast('Image uploaded to S3', 'success');

    // ── Steps 3–6: Backend processing ─────────────
    // We can't poll Step Functions from the browser, so we
    // animate the pipeline steps on a realistic timer and then
    // show the expected CloudFront URLs.

    // SQS → Step Functions
    setStep('queue', 'active');
    log('⏳ Waiting for SQS → Step Functions trigger…');
    await sleep(2000);
    setStep('queue', 'done');

    // Validate
    setStep('validate', 'active');
    log('⏳ Validate image…');
    await sleep(2500);
    setStep('validate', 'done');

    // Process (Parallel)
    setStep('process', 'active');
    log('⏳ Resize + Watermark (parallel)…');
    await sleep(4000);
    setStep('process', 'done');

    // Store
    setStep('store', 'active');
    log('⏳ Store to final paths + DynamoDB…');
    await sleep(2000);
    setStep('store', 'done');

    // Done
    setStep('done', 'done');
    setBadge('done');
    toast('Pipeline complete — check CloudFront URLs below', 'success');

    // ── Show results ──────────────────────────────
    showResults(presignData.image_id, cfDomain);
    log('✅ Pipeline finished', { image_id: presignData.image_id });

  } catch (err) {
    // Mark current active step as error
    STEP_IDS.forEach(id => {
      if ($(`step-${id}`).classList.contains('active')) setStep(id, 'error');
    });
    setBadge('error');
    toast(err.message, 'error');
    log('❌ Error', err.message);
  } finally {
    btnUpload.disabled = false;
  }
}

function uploadFileToS3(url, file) {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open('PUT', url, true);
    xhr.setRequestHeader('Content-Type', file.type);

    xhr.upload.addEventListener('progress', (e) => {
      if (e.lengthComputable) {
        const pct = Math.round((e.loaded / e.total) * 100);
        uploadFill.style.width = pct + '%';
        uploadText.textContent = pct + '%';
      }
    });

    xhr.addEventListener('load', () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        uploadFill.style.width = '100%';
        uploadText.textContent = '100%';
        resolve();
      } else {
        reject(new Error(`S3 upload failed (${xhr.status}): ${xhr.responseText}`));
      }
    });

    xhr.addEventListener('error', () => reject(new Error('Network error during S3 upload')));
    xhr.addEventListener('abort', () => reject(new Error('S3 upload aborted')));

    xhr.send(file);
  });
}

function showResults(imageId, cfDomain) {
  const variants = [
    { name: 'Thumbnail', path: `thumbnails/${imageId}.jpg` },
    { name: 'Medium',    path: `medium/${imageId}.jpg` },
    { name: 'Full',      path: `full/${imageId}.jpg` },
  ];

  const baseUrl = cfDomain ? `https://${cfDomain.replace(/^https?:\/\//, '')}` : '';

  resultsGrid.innerHTML = variants.map(v => {
    const url = baseUrl ? `${baseUrl}/${v.path}` : '#';
    return `
      <a class="result-card" href="${url}" target="_blank" rel="noopener" title="Open ${v.name} in new tab">
        <img src="${url}" alt="${v.name}" onerror="this.style.display='none'" />
        <div class="result-card-label">${v.name}</div>
      </a>
    `;
  }).join('');

  resultsMeta.innerHTML = `
    <strong>Image ID:</strong> ${imageId}<br>
    <strong>CloudFront:</strong> ${baseUrl || '<em>not configured</em>'}<br>
    <strong>Paths:</strong><br>
    ${variants.map(v => `  • ${v.path}`).join('<br>')}
  `;

  resultsEl.classList.remove('hidden');
}
