<script setup>
import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import FileDrop from './FileDrop.vue'
import { listPrinters, postForBlob, submitPrint } from '../api'

const messages = {
  unauthorized: '请检查右上角的接入令牌后重试',
  payload_too_large: '文件过大，请减少文件或压缩后再试',
  too_many_files: '文件过多，请减少文件数量后再试',
  unsupported_file_type: '只支持 PDF，请移除其他文件',
  invalid_pdf: '无法读取 PDF，请确认文件完整且未加密',
  pdf_operation_failed: '无法准备打印文件，请检查文档后重试',
  render_failed: '无法生成测试页，请稍后重试',
  invalid_parameter: '打印选项无效，请重新选择后再试',
  printer_unavailable: '无法使用本机打印，请刷新打印机列表',
  printer_not_found: '找不到所选打印机，请刷新列表后重选',
  print_unsupported: '打印机不支持当前设置，请刷新列表后重选',
  print_forbidden: '无法直接打印，请在本机打开此页面',
  timeout: '请求超时，请检查连接后重试',
  network: '无法连接服务，请检查网络后重试',
  list_failed: '无法读取打印机，请稍后重试',
  preview_failed: '无法准备打印预览，请检查文件后重试',
  dialog_failed: '无法打开打印窗口，请允许浏览器打印 PDF 后重试',
}
function message(code, fallback) {
  const key = Object.hasOwn(messages, code) ? code : fallback
  return `[${key}] ${messages[key]}`
}

const lifetime = new AbortController()
const printers = shallowRef([])
const printerId = ref('')
const printer = computed(() => printers.value.find((p) => p.id === printerId.value))
const listing = ref(false)
const listError = ref('')
const browser = ref(false)
const manual = computed(() => printer.value?.duplex !== 'auto')
const bindings = computed(() => !manual.value && printer.value.bindings?.length
  ? printer.value.bindings : ['long', 'short'])
const binding = ref('long')
const fill = ref('auto')
const testOrientation = ref('portrait')
const face = ref('down')
const order = ref('forward')
const calibrated = ref(false)
const needsCalibration = computed(() => manual.value && !calibrated.value
  && (!printer.value?.face || !printer.value?.order))
const fields = computed(() => ({
  mode: manual.value ? 'manual' : 'auto', binding: binding.value, fill_blank: fill.value,
  face: face.value, order: order.value,
}))

async function discover() {
  if (listing.value || locked.value) return
  listing.value = true
  listError.value = ''
  printerId.value = ''
  printers.value = []
  browser.value = false
  try {
    const data = await listPrinters(lifetime.signal)
    if (lifetime.signal.aborted) return
    printers.value = data.available ? data.printers : []
    browser.value = !printers.value.length
  } catch (e) {
    if (!lifetime.signal.aborted) listError.value = message(e.code, 'list_failed')
  } finally {
    listing.value = false
  }
}
onMounted(discover)

// Never remember a destination. Only apply corrections to the same known queue.
const calibrationKey = computed(() => `openpdf.duplex.printer.${printerId.value}`)
watch([printer, browser], () => {
  let saved
  try {
    if (printer.value && manual.value) saved = JSON.parse(localStorage.getItem(calibrationKey.value))
  } catch { /* Storage is optional. */ }
  calibrated.value = !!saved
  face.value = (saved?.face || printer.value?.face) === 'up' ? 'up' : 'down'
  order.value = (saved?.order || printer.value?.order) === 'reverse' ? 'reverse' : 'forward'
  if (!bindings.value.includes(binding.value)) binding.value = bindings.value[0]
})
function saveCalibration() {
  calibrated.value = true
  if (!printer.value) return
  try {
    localStorage.setItem(calibrationKey.value, JSON.stringify({ face: face.value, order: order.value }))
  } catch { /* Private browsing can disable storage. */ }
}

const files = ref([])
const sampleFile = shallowRef(null)
const testHint = computed(() => {
  const flip = binding.value === 'short' ? '像翻台历一样沿短边翻开' : '像翻书一样沿长边翻开'
  return `${flip}，1 的背面应是 2，3 的背面应是 4，数字都应正立。`
})
function selectFiles(next) {
  if (locked.value) return
  // A calibration sheet must never become the cover of a real document.
  files.value = next.filter((file) => file !== sampleFile.value)
  sampleFile.value = null
}

const preparing = ref(false)
const error = ref('')
const guide = shallowRef(null)
const views = ref([])
const active = ref(0)
const current = computed(() => views.value[active.value])
let debounce, controller, deadline
function clearPreview() {
  clearTimeout(debounce)
  clearTimeout(deadline)
  controller?.abort()
  for (const view of views.value) URL.revokeObjectURL(view.url)
  views.value = []
  active.value = 0
  guide.value = null
  preparing.value = false
  error.value = ''
}
onUnmounted(() => {
  lifetime.abort()
  clearPreview()
})

async function prepare(test = false) {
  clearPreview()
  preparing.value = true
  controller = new AbortController()
  const { signal } = controller
  deadline = setTimeout(() => {
    controller.abort()
    preparing.value = false
    error.value = message('timeout')
  }, test ? 15_000 : 300_000)
  try {
    if (test) {
      const sample = await postForBlob(`/api/v1/print/test?orientation=${testOrientation.value}`, { signal })
      if (signal.aborted) return
      sampleFile.value = new File([sample.blob], '双面测试.pdf', { type: 'application/pdf' })
      files.value = [sampleFile.value]
      return
    }
    const out = await postForBlob('/api/v1/print/duplex', {
      files: files.value.map((file) => ({ field: 'files', file })), fields: fields.value, signal,
    })
    if (signal.aborted) return
    let pdfs = [{ label: '双面 PDF', blob: out.blob }]
    if (manual.value) {
      const { readKit } = await import('../duplexPreview')
      const kit = await readKit(out.blob, signal)
      if (signal.aborted) return
      if (kit.guide.pages !== 1 && !kit.guide.refeed?.length) throw new Error()
      guide.value = kit.guide
      pdfs = kit.views
    }
    if (pdfs.some(({ blob }) => !blob.size || blob.type !== 'application/pdf')) throw new Error()
    views.value = pdfs.map(({ label, blob }) => ({ label, blob, url: URL.createObjectURL(blob) }))
  } catch (e) {
    if (!signal.aborted) error.value = message(e.code, test ? 'render_failed' : 'preview_failed')
  } finally {
    if (!signal.aborted) {
      clearTimeout(deadline)
      preparing.value = false
    }
  }
}

// Invalidate synchronously, including during the previous request or ZIP read.
watch([files, printer, browser, fields], () => {
  clearPreview()
  if ((!printer.value && !browser.value) || !files.value.length) return
  preparing.value = true
  debounce = setTimeout(() => prepare(), 350)
}, { flush: 'sync' })

// The workflow, never the preview tab, selects the PDF for a print action.
const step = ref('start') // start → flip → done, or start → done
const submitting = ref(false)
const uncertain = ref(false)
const locked = computed(() => preparing.value || submitting.value || uncertain.value || step.value !== 'start')
// Face-up printers must print the back (even pages) first so the front (odd
// pages) ends up on top of the final stack; face-down printers print front first.
const faceUp = computed(() => face.value === 'up')
const firstSide = computed(() => (faceUp.value ? 'back' : 'front'))
const secondSide = computed(() => (faceUp.value ? 'front' : 'back'))
const sideName = (pass) => (pass === 'front' ? '正面' : '背面')
const firstSideName = computed(() => sideName(firstSide.value))
const pass = computed(() => {
  if (!manual.value) return 'duplex'
  if (guide.value?.pages === 1) return 'single'
  return step.value === 'flip' ? secondSide.value : firstSide.value
})
const passLabel = computed(() => {
  if (pass.value === 'duplex') return '打印双面'
  if (pass.value === 'single') return '打印'
  return (step.value === 'flip' ? '已翻纸，打印' : '打印') + sideName(pass.value)
})
const target = computed(() => views.value[pass.value === 'back' ? 1 : 0])
const canPrint = computed(() => !submitting.value && !uncertain.value && step.value !== 'done'
  && !!target.value && (!browser.value || !!target.value.frame))

function advance() {
  error.value = ''
  uncertain.value = false
  step.value = pass.value === secondSide.value ? 'done' : 'flip'
  if (step.value === 'flip') active.value = secondSide.value === 'back' ? 1 : 0
}
function resetJob() {
  if (submitting.value) return
  step.value = 'start'
  active.value = 0
  uncertain.value = false
  error.value = ''
}
async function printCurrent(event) {
  if (event.detail > 1 || !canPrint.value) return
  submitting.value = true
  error.value = ''
  try {
    if (browser.value) {
      // Stay inside the click gesture. The dialog has no success/cancel result.
      target.value.frame.contentWindow.print()
    } else {
      const result = await submitPrint({
        printerId: printerId.value, pass: pass.value, binding: binding.value,
        blob: target.value.blob, signal: lifetime.signal,
      })
      if (lifetime.signal.aborted) return
      if (result?.status !== 'queued') throw new Error()
    }
    advance()
  } catch (e) {
    if (lifetime.signal.aborted) return
    if (browser.value) {
      error.value = message('dialog_failed')
    } else if (e.code === 'timeout' || e.code === 'network' || !Object.hasOwn(messages, e.code)) {
      uncertain.value = true
      const code = ['network', 'timeout', 'print_failed'].includes(e.code) ? e.code : 'submit_unknown'
      error.value = `[${code}] ${code === 'timeout' ? '提交超时' : '提交结果不明'}，请先检查打印队列，避免重复打印。`
    } else {
      error.value = message(e.code)
    }
  } finally {
    submitting.value = false
  }
}
function retryDialog(event) {
  if (event.detail > 1 || submitting.value) return
  step.value = step.value === 'done' && guide.value.pages > 1 ? 'flip' : 'start'
  active.value = step.value === 'flip' ? (secondSide.value === 'back' ? 1 : 0) : 0
  printCurrent(event)
}
</script>

<template>
  <section class="card duplex">
    <h2>双面打印</h2>
    <p v-if="step === 'start'" class="sub">选择打印机后自动确定打印方式。多份 PDF 按列表顺序连续打印。</p>
    <p v-else class="sub">{{ printer?.name || '浏览器打印窗口' }}</p>
    <div class="md-workspace">
      <div class="controls">
        <fieldset v-show="step === 'start'" :disabled="locked">
          <div class="row">
            <div class="field">
              <label for="printer">打印机</label>
              <select id="printer" v-model="printerId" :disabled="!printers.length">
                <option disabled value="">{{ listing ? '正在查找打印机…' : browser ? '在浏览器打印窗口选择' : '请选择打印机' }}</option>
                <option v-for="p in printers" :key="p.id" :value="p.id">{{ p.name }}</option>
              </select>
            </div>
            <button class="ghost" :disabled="listing" @click="discover">{{ listError ? '重试' : '刷新' }}</button>
          </div>
          <div v-if="listError" class="error-box" role="alert">{{ listError }}</div>
          <template v-if="printer || browser">
            <div class="hint" aria-live="polite">
              <template v-if="guide?.pages === 1">只有一页，无需翻纸。{{ browser ? '请在打印窗口选择单面。' : '' }}</template>
              <template v-else-if="browser">无法直接打印。请在两次打印窗口中选择同一台打印机，单面、每张一页，不要勾选逆序。</template>
              <template v-else-if="!manual">支持自动双面，将直接提交到打印队列。</template>
              <template v-else>{{ printer.duplex === 'manual' ? '仅支持单面' : '未能识别双面能力' }}，将分两遍单面打印。</template>
              <div v-if="needsCalibration && guide?.pages !== 1">按印面朝{{ face === 'up' ? '上' : '下' }}、{{ order === 'reverse' ? '末' : '首' }}页先出准备，请先用测试页校准。</div>
            </div>
            <FileDrop :model-value="files" :inert="locked" multiple ordered accept=".pdf" label="点击或拖拽 PDF 到此处"
              :hint="sampleFile ? '选择文件后将替换测试页' : '可选择多个文件，用上下箭头调整顺序'" @update:model-value="selectFiles" />
            <div class="row">
              <div class="field">
                <label for="binding">装订边</label>
                <select id="binding" v-model="binding" :disabled="bindings.length === 1">
                  <option v-for="edge in bindings" :key="edge" :value="edge">{{ edge === 'long' ? '长边翻页' : '短边翻页' }}</option>
                </select>
              </div>
              <div class="field">
                <label for="fill">合并后为奇数页时</label>
                <select id="fill" v-model="fill">
                  <option value="auto">末尾补一页空白</option><option value="never">不补空白页</option>
                </select>
              </div>
            </div>
            <details v-if="manual" :key="printerId" class="calibration">
              <summary>校准出纸方式</summary>
              <div class="row" @change="saveCalibration">
                <div class="field">
                  <label for="face">出纸时印刷面</label>
                  <select id="face" v-model="face">
                    <option value="down">朝下</option><option value="up">朝上</option>
                  </select>
                </div>
                <div class="field">
                  <label for="order">第一遍出纸顺序</label>
                  <select id="order" v-model="order">
                    <option value="forward">首页先出</option><option value="reverse">末页先出</option>
                  </select>
                </div>
              </div>
            </details>
            <div v-if="!files.length" class="row test">
              <button class="ghost" @click="prepare(true)">用 4 页测试翻纸</button>
              <select v-model="testOrientation" aria-label="测试页方向">
                <option value="portrait">竖版</option><option value="landscape">横版</option>
              </select>
              <span>只需两张 A4 纸</span>
            </div>
          </template>
        </fieldset>
        <div v-if="sampleFile && step !== 'flip'" class="hint">{{ testHint }}</div>
        <div v-if="guide?.pages > 1" class="guide">
          <strong>共 {{ guide.pages }} 页{{ guide.blank_added ? '，另补 1 页空白' : '' }} · 偶数页{{ guide.reverse_even ? '倒序' : '正序' }}</strong>
          <template v-if="step === 'flip'">
            <p role="status">{{ browser ? '浏览器无法确认打印结果。' : firstSideName + '已提交到打印队列。' }}请等{{ firstSideName }}全部印好，再按以下步骤放纸：</p>
            <ol><li v-for="line in guide.refeed" :key="line">{{ line }}</li></ol>
          </template>
        </div>
        <div v-if="error" class="error-box" role="alert">{{ error }}</div>
        <div v-if="step === 'done'" class="result-box" role="status">
          {{ browser ? '浏览器无法确认打印结果，请检查出纸。' : '已提交到打印队列，请检查出纸。' }}
        </div>
        <div v-if="printer || browser" class="row actions">
          <button v-if="preparing" class="ghost" @click="clearPreview">取消准备</button>
          <button v-else-if="files.length && !views.length" class="ghost" @click="prepare()">重新生成预览</button>
          <template v-else-if="uncertain">
            <button v-if="pass === firstSide" class="ghost" @click="advance">{{ firstSideName }}已印好</button>
            <button class="ghost" @click="uncertain = false; error = ''">确认未入队，返回</button>
          </template>
          <button v-else-if="step !== 'done' && views.length" :key="pass" class="primary" :disabled="!canPrint" @click="printCurrent">
            <span v-if="submitting" class="spinner"></span>{{ submitting ? '提交中…' : passLabel }}
          </button>
          <button v-if="browser && step !== 'start'" class="ghost" @click="retryDialog">
            已取消，重试{{ step === 'flip' ? '正面' : guide.pages === 1 ? '' : '背面' }}
          </button>
          <button v-if="step !== 'start' || uncertain" class="ghost" :disabled="submitting" @click="resetJob">重新设置</button>
        </div>
      </div>
      <div class="md-preview" :aria-busy="preparing">
        <div class="md-preview-head">
          <strong>打印预览</strong>
          <span v-if="preparing" class="spinner dark"></span>
          <div v-if="views.length > 1" class="mode-switch" role="group" aria-label="预览页组">
            <button v-for="(view, i) in views" :key="view.label" :aria-pressed="i === active"
              :class="{ active: i === active }" @click="active = i">{{ view.label }}</button>
          </div>
          <span class="spacer"></span>
          <a v-if="current" :href="current.url" target="_blank" rel="noreferrer">新窗口打开</a>
        </div>
        <!-- Both dialog targets must be loaded before the click, even on the other preview tab. -->
        <div v-if="current" class="frames">
          <template v-for="(view, i) in views" :key="view.url">
            <iframe v-if="browser || i === active" :src="view.url" class="md-preview-frame" :title="view.label + '预览'"
              :inert="i !== active" :class="{ inactive: i !== active }" @load="view.frame = $event.target"></iframe>
          </template>
        </div>
        <div v-else class="md-preview-empty">
          <span v-if="preparing">正在准备打印文件…</span>
          <span v-else-if="error || listError">暂无预览，请查看提示。</span>
          <span v-else>{{ printer || browser ? '选择 PDF 或使用测试页后自动预览' : '请先选择打印机' }}</span>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.controls, .field { min-width: 0; }
.sub { overflow-wrap: anywhere; }
fieldset { border: 0; min-width: 0; padding: 0; margin: 0; }
fieldset:disabled :deep(.dropzone), button.ghost:disabled { opacity: .6; cursor: not-allowed; }
.mode-switch { margin: 0; }
.controls > * + *, fieldset > * + * { margin-top: 14px; }
.row .field { flex: 1 1 145px; }
select { min-width: 0; max-width: 100%; }
.test, .actions, .hint { color: var(--muted); font-size: 13px; }
.test, .actions { align-items: center; }
.actions:empty { display: none; }
summary { cursor: pointer; color: var(--brand); font-size: 13px; }
.calibration .row { margin-top: 6px; }
.guide { border-top: 1px solid var(--line); padding-top: 12px; font-size: 13px; }
.guide p { margin: 6px 0; }
.guide ol { padding-left: 20px; margin: 0; }
.guide li + li { margin-top: 5px; }
.md-preview-head { flex-wrap: wrap; }
.md-preview-empty { color: var(--muted); }
.frames { position: relative; }
.inactive { position: absolute; inset: 0; opacity: 0; pointer-events: none; }
@media (max-width: 640px) {
  .md-workspace { grid-template-columns: minmax(0, 1fr); }
  button, select, summary, .md-preview-head a { min-height: 44px; }
  select { font-size: 16px; }
  summary, .md-preview-head a { line-height: 44px; }
  .md-preview-empty { height: 220px; }
  :deep(.filelist li) { gap: 4px; padding: 4px; flex-wrap: wrap; }
  :deep(.filelist .name) { min-width: 80px; }
  :deep(.filelist .mini) { min-width: 44px; min-height: 44px; }
}
</style>
