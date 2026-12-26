import { BlobReader, BlobWriter, TextWriter, ZipReader } from '@zip.js/zip.js/lib/zip-core-native.js'

// Read only our own server's three entries. The same ZIP remains available
// for download; there is no second upload or client-side page reordering.
export async function readKit(blob, signal) {
  const reader = new ZipReader(new BlobReader(blob), { useWebWorkers: false, checkCrc32: true, signal })
  try {
    const entries = await reader.getEntries()
    const entry = (name) => entries.find((e) => e.filename === name)
    const guide = JSON.parse(await entry('instructions.json').getData(new TextWriter()))
    const views = []
    for (const label of guide.pages === 1 ? ['奇数页'] : ['奇数页', '偶数页']) {
      const pdf = await entry(`${label}.pdf`).getData(new BlobWriter('application/pdf'))
      views.push({ label, blob: pdf })
    }
    return { guide, views }
  } finally {
    await reader.close()
  }
}
