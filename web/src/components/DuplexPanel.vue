<script setup>
import { computed, onUnmounted, ref, shallowRef, watch } from 'vue'
import FileDrop from './FileDrop.vue'
import { downloadBlob, formatBytes, postForBlob } from '../api'

const settingsKey = 'openpdf.duplex'
const presets = [
  { id: 'laser', label: '激光 · 面朝下，顺序出纸', face: 'down', order: 'forward' },
  { id: 'inkjet', label: '喷墨 · 面朝上，倒序出纸', face: 'up', order: 'reverse' },
  { id: 'custom', label: '自定义出纸方式' },
]
function loadSettings() {
  try {
    return JSON.parse(localStorage.getItem(settingsKey)) || {}
  } catch {
    return {}
  }
}
const saved = loadSettings()
const mode = ref(saved.mode === 'manual' ? 'manual' : 'auto')
const manual = computed(() => mode.value === 'manual')
const printer = ref(presets.find((p) => p.id === saved.printer) || presets[0])
const face = ref(saved.face === 'up' ? 'up' : 'down')
const order = ref(saved.order === 'reverse' ? 'reverse' : 'forward')
const binding = ref(saved.binding === 'short' ? 'short' : 'long')
const fill = ref(saved.fill_blank === 'never' ? 'never' : 'auto')
const fields = computed(() => ({
  mode: mode.value, binding: binding.value, fill_blank: fill.value,
  face: printer.value.face || face.value, order: printer.value.order || order.value,
}))
watch(fields, (value) => {
  try {
    localStorage.setItem(settingsKey, JSON.stringify({ ...value, printer: printer.value.id }))
  } catch {
    // Private browsing may disable storage. Printing still works.
  }
})

const files = ref([])
const sampleFile = shallowRef(null)
const testHint = '沿装订边翻开，两面的箭头应在同一侧，且都朝上。'
function selectFiles(next) {
  // A calibration sheet must never become the cover of a real document.
  files.value = next.filter((file) => file !== sampleFile.value)
  sampleFile.value = null
}
const busy = ref(false)
const error = ref('')
const result = shallowRef(null)
const guide = ref(null)
const views = ref([])
const active = ref(0)
const current = computed(() => views.value[active.value])
const messages = {
  unauthorized: '请检查右上角的接入令牌后重试',
  payload_too_large: '文件过大，请减少文件或压缩后再试',
  too_many_files: '文件过多，请减少文件数量后再试',
  unsupported_file_type: '双面打印只支持 PDF 文件，请移除其他文件',
  invalid_pdf: '无法读取 PDF，请确认文件完整且未加密',
  pdf_operation_failed: '生成打印文件失败，请检查文档后重试',
  render_failed: '无法生成测试页，请稍后重试',
  invalid_parameter: '打印选项无效，请重新选择后再试',
}

let timer, controller, timeout
function reset() {
  clearTimeout(timer)
  clearTimeout(timeout)
  controller?.abort()
  for (const view of views.value) URL.revokeObjectURL(view.url)
  views.value = []
  active.value = 0
  guide.value = null
  result.value = null
  busy.value = false
  error.value = ''
}
onUnmounted(reset)

async function generate(test = false) {
  reset()
  controller = new AbortController()
  const { signal } = controller
  timeout = setTimeout(() => {
    controller.abort()
    busy.value = false
    error.value = '[timeout] 处理超时，请检查连接或减少文件数量后重试'
  }, test ? 15_000 : 300_000)
  busy.value = true
  try {
    if (test) {
      const sample = await postForBlob('/api/v1/print/test', { signal })
      if (signal.aborted) return
      sampleFile.value = new File([sample.blob], '双面测试.pdf', { type: 'application/pdf' })
      files.value = [sampleFile.value]
      return
    }
    const out = await postForBlob('/api/v1/print/duplex', {
      files: files.value.map((file) => ({ field: 'files', file })), fields: fields.value, signal,
    })
    if (signal.aborted) return
    result.value = out
    let pdfs = [{ label: '双面 PDF', blob: out.blob }]
    if (manual.value) {
      const { readKit } = await import('../duplexPreview')
      const kit = await readKit(out.blob, signal)
      if (signal.aborted) return
      guide.value = kit.guide
      pdfs = kit.views
    }
    views.value = pdfs.map(({ label, blob }) => ({ label, url: URL.createObjectURL(blob) }))
  } catch (e) {
    if (signal.aborted) return
    if (result.value) {
      error.value = '[preview_failed] 无法预览套件，请下载 ZIP 并查看其中的放纸指引。'
    } else {
      const code = e.code || 'network'
      error.value = `[${code}] ${messages[code] || '无法生成打印文件，请检查连接后重试'}`
    }
  } finally {
    if (!signal.aborted) {
      clearTimeout(timeout)
      busy.value = false
    }
  }
}

// Invalidate immediately, including while the previous ZIP is being read.
watch([files, fields], () => {
  reset()
  if (!files.value.length) return
  busy.value = true
  timer = setTimeout(() => generate(), 350)
})
</script>

<template>
  <section class="card duplex">
    <h2>双面打印</h2>
    <p class="sub">按列表顺序合并 PDF，文件之间不插空白页。这里只生成文件，不会直接发送到打印机。</p>
    <div class="md-workspace">
      <div class="controls">
        <div class="mode-switch" role="group" aria-label="打印方式">
          <button :class="{ active: !manual }" :aria-pressed="!manual" @click="mode = 'auto'">自动双面</button>
          <button :class="{ active: manual }" :aria-pressed="manual" @click="mode = 'manual'">手动翻纸</button>
        </div>
        <FileDrop :model-value="files" multiple ordered accept=".pdf" label="点击或拖拽 PDF 到此处"
          :hint="sampleFile ? '选择文件后将替换测试页' : '可选择多个文件，用上下箭头调整顺序'" @update:model-value="selectFiles" />
        <div v-if="!files.length" class="row test">
          <button class="ghost" :disabled="busy" @click="generate(true)">用 4 页测试翻纸</button>
          <span>只需两张 A4 纸</span>
        </div>
        <div v-if="manual" class="field">
          <label for="printer">打印机出纸方式</label>
          <select id="printer" v-model="printer">
            <option v-for="p in presets" :key="p.id" :value="p">{{ p.label }}</option>
          </select>
        </div>
        <div v-if="manual && printer.id === 'custom'" class="row">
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
        <div class="row">
          <div class="field">
            <label for="binding">装订边</label>
            <select id="binding" v-model="binding">
              <option value="long">长边翻页</option><option value="short">短边翻页</option>
            </select>
          </div>
          <div class="field">
            <label for="fill">合并后为奇数页时</label>
            <select id="fill" v-model="fill">
              <option value="auto">末尾补一页空白</option><option value="never">不补空白页</option>
            </select>
          </div>
        </div>
        <div class="row actions">
          <button class="primary" :disabled="!result" @click="downloadBlob(result.blob, result.filename)">
            <span v-if="busy && !result" class="spinner"></span>{{ busy && !result ? '生成中…' : manual ? '下载翻纸套件 ZIP' : '下载双面 PDF' }}
          </button>
          <span v-if="result">{{ formatBytes(result.blob.size) }}</span>
          <button v-if="error && files.length" class="ghost" @click="generate()">重试</button>
        </div>
        <div v-if="error" class="error-box" role="alert">{{ error }}</div>
        <div class="guide" aria-live="polite">
          <template v-if="guide">
            <strong>共 {{ guide.pages }} 页{{ guide.blank_added ? '，另补 1 页空白' : '' }}<template v-if="guide.pages > 1"> · 偶数页{{ guide.reverse_even ? '倒序' : '正序' }}</template></strong>
            <ol><li v-for="step in guide.steps" :key="step">{{ step }}</li></ol>
          </template>
          <template v-else-if="manual">生成套件后，按放纸指引分两遍单面打印。第一次使用时，请先用测试页确认进纸方向。</template>
          <template v-else>
            打开 PDF，在打印窗口选择双面打印，沿{{ binding === 'long' ? '长' : '短' }}边翻页。
            <span v-if="sampleFile">{{ testHint }}</span>
          </template>
        </div>
      </div>
      <div class="md-preview" :aria-busy="busy">
        <div class="md-preview-head">
          <strong>打印预览</strong>
          <span v-if="busy" class="spinner dark"></span>
          <div v-if="views.length > 1" class="mode-switch" role="group" aria-label="预览页组">
            <button v-for="(view, i) in views" :key="view.label" :aria-pressed="i === active"
              :class="{ active: i === active }" @click="active = i">{{ view.label }}</button>
          </div>
          <span class="spacer"></span>
          <a v-if="current" :href="current.url" target="_blank" rel="noreferrer">新窗口打开</a>
        </div>
        <iframe v-if="current" :src="current.url" class="md-preview-frame" :title="current.label + '预览'"></iframe>
        <div v-else-if="error" class="md-preview-empty">暂无预览，请查看提示。</div>
        <div v-else class="md-preview-empty">
          <span>{{ busy ? '正在准备打印文件…' : '选择 PDF 或使用测试页后自动预览' }}</span>
          <span class="sub-line">测试时{{ testHint }}</span>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.controls, .field { min-width: 0; }
.mode-switch { margin: 0; }
.controls > * + * { margin-top: 14px; }
.row .field { flex: 1 1 145px; }
select { min-width: 0; max-width: 100%; }
.test, .actions { align-items: center; color: var(--muted); font-size: 13px; }
.guide { border-top: 1px solid var(--line); padding-top: 12px; font-size: 13px; }
.guide ol { padding-left: 20px; margin: 6px 0 0; }
.guide li + li { margin-top: 5px; }
.md-preview-head { flex-wrap: wrap; }
.md-preview-empty { color: var(--muted); }
.sub-line { max-width: 32em; }
@media (max-width: 640px) {
  .md-workspace { grid-template-columns: minmax(0, 1fr); }
  .mode-switch button, .actions button, .ghost, select { min-height: 44px; }
  .md-preview-empty { height: 220px; }
  :deep(.filelist li) { gap: 4px; padding: 4px; flex-wrap: wrap; }
  :deep(.filelist .name) { min-width: 80px; }
  :deep(.filelist .mini) { min-width: 44px; min-height: 44px; }
}
</style>
