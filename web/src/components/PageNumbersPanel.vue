<script setup>
import { ref, computed, watch, onUnmounted } from 'vue'
import FileDrop from './FileDrop.vue'
import { postForBlob, downloadBlob, formatBytes } from '../api'

const files = ref([])
const format = ref('')
const position = ref('bc')
const fontSize = ref(10)
const margin = ref(8)
const startAt = ref(1)
const skipFirst = ref(false)

const error = ref('')
const previewing = ref(false)
const previewUrl = ref('')
const lastResult = ref(null)
const lastKey = ref('')

const SAMPLE = '第 {p} 页，共 {P} 页'

const ready = computed(() => files.value.length > 0)

function inputKey() {
  const f = files.value[0]
  return JSON.stringify({
    file: f ? `${f.name}:${f.size}:${f.lastModified}` : '',
    format: format.value.trim(),
    position: position.value,
    fontSize: fontSize.value,
    margin: margin.value,
    startAt: startAt.value,
    skipFirst: skipFirst.value,
  })
}

function buildRequest() {
  const fields = {
    format: format.value.trim(),
    position: position.value,
    font_size: String(fontSize.value),
    margin: String(margin.value),
    start_at: String(startAt.value),
    skip_first: skipFirst.value ? 'true' : '',
  }
  return { fields, files: [{ field: 'file', file: files.value[0] }] }
}

let seq = 0
let controller = null
let timer = null

function applyResult(out) {
  if (previewUrl.value) URL.revokeObjectURL(previewUrl.value)
  previewUrl.value = URL.createObjectURL(out.blob)
  lastResult.value = out
  lastKey.value = inputKey()
}

async function convert() {
  const mySeq = ++seq
  if (controller) controller.abort()
  controller = new AbortController()
  previewing.value = true
  error.value = ''
  try {
    const { files: fs, fields } = buildRequest()
    const out = await postForBlob('/api/v1/page-numbers', { files: fs, fields, signal: controller.signal })
    if (mySeq !== seq) return null
    applyResult(out)
    return out
  } catch (e) {
    if (mySeq !== seq || e?.name === 'AbortError') return null
    error.value = `${e.code}: ${e.message}`
    return null
  } finally {
    if (mySeq === seq) previewing.value = false
  }
}

// Live preview: new file converts immediately; option changes re-convert
// after a short debounce.
watch(files, () => {
  if (ready.value) convert()
})
watch([format, position, fontSize, margin, startAt, skipFirst], () => {
  if (ready.value) scheduleConvert()
})

function scheduleConvert() {
  clearTimeout(timer)
  timer = setTimeout(() => convert(), 400)
}

async function download() {
  if (!ready.value || previewing.value) return
  let out = lastResult.value
  if (!out || lastKey.value !== inputKey()) out = await convert()
  if (out) downloadBlob(out.blob, out.filename)
}

onUnmounted(() => {
  clearTimeout(timer)
  if (controller) controller.abort()
  if (previewUrl.value) URL.revokeObjectURL(previewUrl.value)
})
</script>

<template>
  <section class="card">
    <h2>PDF 加页码</h2>
    <p class="sub">
      给没有页码的 PDF 加页脚（或页眉）：左侧选择文件与样式，右侧实时预览，满意后再下载。
    </p>

    <div class="md-workspace">
      <div class="md-input-col">
        <FileDrop v-model="files" accept=".pdf" label="点击或拖拽 PDF 到此处" hint="单个 PDF 文件" />

        <div class="field" style="margin-top: 12px; max-width: 100%">
          <label>页码格式</label>
          <input v-model="format" type="text" :placeholder="SAMPLE" />
          <span class="field-hint">{p} 表示当前页码，{P} 表示总页数，如“{p} / {P}”</span>
        </div>

        <div class="row" style="margin-top: 14px">
          <div class="field">
            <label>位置</label>
            <select v-model="position">
              <option value="bc">页脚居中</option>
              <option value="bl">页脚左</option>
              <option value="br">页脚右</option>
              <option value="tc">页眉居中</option>
              <option value="tl">页眉左</option>
              <option value="tr">页眉右</option>
            </select>
          </div>
          <div class="field">
            <label>字号，磅</label>
            <input v-model.number="fontSize" type="number" min="6" max="36" />
          </div>
          <div class="field">
            <label>边距，毫米</label>
            <input v-model.number="margin" type="number" min="0" max="40" />
          </div>
          <div class="field">
            <label>起始页码</label>
            <input v-model.number="startAt" type="number" min="1" max="100000" />
          </div>
        </div>

        <label class="check">
          <input v-model="skipFirst" type="checkbox" />
          首页不显示页码（封面）
        </label>

        <div style="margin-top: 12px">
          <button class="primary" :disabled="!ready || previewing" @click="download">
            <span v-if="previewing" class="spinner"></span>{{ previewing ? '处理中…' : '下载 PDF' }}
          </button>
        </div>
      </div>

      <div class="md-preview">
        <div class="md-preview-head">
          <span v-if="previewing" class="spinner dark"></span>
          <strong>预览</strong>
          <span v-if="lastResult" class="meta">
            {{ lastResult.filename }} · {{ formatBytes(lastResult.blob.size) }}
          </span>
          <span class="spacer"></span>
          <a v-if="previewUrl" :href="previewUrl" target="_blank" rel="noreferrer">新窗口打开</a>
        </div>
        <iframe v-if="previewUrl" :src="previewUrl" class="md-preview-frame" title="PDF 预览"></iframe>
        <div v-else class="md-preview-empty">
          <span>选择 PDF 后将自动预览加页码的效果</span>
          <span class="sub-line">支持自定义格式、位置、字号、边距与起始页码</span>
        </div>
      </div>
    </div>

    <div v-if="error" class="error-box">{{ error }}</div>
  </section>
</template>
