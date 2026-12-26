// Thin API client shared by all panels. The optional bearer token is kept
// in localStorage and attached to every request.

const TOKEN_KEY = 'openpdf.token'

export function getToken() {
  return localStorage.getItem(TOKEN_KEY) || ''
}

export function setToken(token) {
  localStorage.setItem(TOKEN_KEY, token || '')
}

export class ApiError extends Error {
  constructor(code, message, status) {
    super(message || code || 'request failed')
    this.code = code
    this.status = status
  }
}

async function toApiError(resp) {
  let code = `http_${resp.status}`
  let message = `${resp.status} ${resp.statusText}`
  try {
    const data = await resp.json()
    if (data && data.error) {
      code = data.error.code || code
      message = data.error.message || message
    }
  } catch {
    /* non-JSON error body */
  }
  return new ApiError(code, message, resp.status)
}

// postFiles sends files and scalar fields as multipart/form-data and either
// returns the response blob (binary endpoints) or parsed JSON (info).
// An optional AbortSignal cancels the in-flight fetch.
export async function postFiles(path, { files = [], fields = {}, signal, headers = {}, redirect } = {}) {
  const form = new FormData()
  for (const f of files) {
    form.append(f.field || 'file', f.file, f.name || f.file.name)
  }
  for (const [k, v] of Object.entries(fields)) {
    if (v === undefined || v === null || v === '') continue
    if (typeof v === 'object') {
      // Guard against ref/composite values leaking into the request and
      // surfacing as "[object Object]" server errors.
      throw new Error(`字段 ${k} 的值不是文本/数字（可能是未取 .value 的响应式对象）`)
    }
    form.append(k, String(v))
  }
  const token = getToken()
  if (token) headers['Authorization'] = `Bearer ${token}`
  const resp = await fetch(path, { method: 'POST', headers, body: form, signal, redirect })
  if (!resp.ok) throw await toApiError(resp)
  return resp
}

export async function postForBlob(path, opts) {
  const resp = await postFiles(path, opts)
  const blob = await resp.blob()
  return { blob, filename: filenameFrom(resp.headers.get('Content-Disposition')) }
}

export async function postForJSON(path, opts) {
  const resp = await postFiles(path, opts)
  return resp.json()
}

export async function getJSON(path, { signal, headers = {}, redirect } = {}) {
  const token = getToken()
  if (token) headers['Authorization'] = `Bearer ${token}`
  const resp = await fetch(path, { headers, signal, redirect })
  if (!resp.ok) throw await toApiError(resp)
  return resp.json()
}

// A timeout does not prove a print job failed. Never replay a submission.
async function printRequest(signal, timeout, request) {
  const controller = new AbortController()
  const cancel = () => controller.abort()
  if (signal?.aborted) cancel()
  signal?.addEventListener('abort', cancel, { once: true })
  const timer = setTimeout(cancel, timeout)
  try {
    return await request({ signal: controller.signal, headers: { 'X-Open-PDF-Print': '1' }, redirect: 'error' })
  } catch (e) {
    if (signal?.aborted || e instanceof ApiError) throw e
    if (controller.signal.aborted) throw new ApiError('timeout', '请求超时')
    throw new ApiError('network', '无法连接打印服务')
  } finally {
    clearTimeout(timer)
    signal?.removeEventListener('abort', cancel)
  }
}

export function listPrinters(signal) {
  return printRequest(signal, 15_000, opts => getJSON('/api/v1/printers', opts))
}

export function submitPrint({ printerId, pass, binding, blob, signal }) {
  return printRequest(signal, 90_000, opts => postForJSON('/api/v1/print/submit', {
    ...opts,
    files: [{ field: 'file', name: 'print.pdf', file: blob }],
    fields: { printer_id: printerId, pass, binding },
  }))
}

function filenameFrom(disposition) {
  if (!disposition) return 'download'
  const m = disposition.match(/filename\*=UTF-8''([^;]+)/i)
  if (m) return decodeURIComponent(m[1])
  const m2 = disposition.match(/filename="?([^";]+)"?/i)
  return m2 ? m2[1] : 'download'
}

export function downloadBlob(blob, filename) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
}

export function formatBytes(n) {
  if (!Number.isFinite(n)) return '-'
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / 1024 / 1024).toFixed(2)} MB`
}
