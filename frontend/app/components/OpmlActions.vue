<script setup lang="ts">
import type { OpmlImportResult } from '../composables/useApi'

const { exportOpml, importOpml } = useFeeds()

const fileInput = ref<HTMLInputElement>()
const fileName = ref('')
const opmlText = ref('')
const validateOnImport = ref(true)
const importing = ref(false)
const exporting = ref(false)
const error = ref('')
const result = ref<OpmlImportResult | null>(null)

function pickFile() {
  fileInput.value?.click()
}

function onFileChange(e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  if (!file) return
  fileName.value = file.name
  result.value = null
  error.value = ''
  file.text().then((text) => { opmlText.value = text })
}

async function doExport() {
  error.value = ''
  exporting.value = true
  try {
    await exportOpml()
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Export failed.'
  } finally {
    exporting.value = false
  }
}

async function doImport() {
  if (!opmlText.value) return
  error.value = ''
  result.value = null
  importing.value = true
  try {
    result.value = await importOpml(opmlText.value, validateOnImport.value)
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Import failed.'
  } finally {
    importing.value = false
    opmlText.value = ''
    fileName.value = ''
    if (fileInput.value) fileInput.value.value = ''
  }
}
</script>

<template>
  <div class="card bg-base-100 shadow-sm border border-base-300">
    <div class="card-body gap-3">
      <h2 class="card-title text-base">
        OPML
      </h2>

      <div class="flex flex-col sm:flex-row gap-4 sm:items-end">
        <div class="flex flex-col gap-2">
          <span class="text-sm text-base-content/60">Import a subscription list from another reader.</span>
          <div class="flex flex-wrap items-center gap-2">
            <input ref="fileInput" type="file" accept=".opml,.xml,text/x-opml,text/xml" class="hidden" @change="onFileChange">
            <button type="button" class="btn btn-outline btn-sm" @click="pickFile">
              {{ fileName || 'Choose OPML file…' }}
            </button>
            <label class="label cursor-pointer gap-2">
              <input v-model="validateOnImport" type="checkbox" class="checkbox checkbox-sm">
              <span class="label-text text-sm">Validate each feed</span>
            </label>
            <button type="button" class="btn btn-primary btn-sm" :disabled="!opmlText || importing" @click="doImport">
              {{ importing ? 'Importing…' : 'Import' }}
            </button>
          </div>
        </div>

        <div class="sm:ml-auto">
          <button type="button" class="btn btn-outline btn-sm" :disabled="exporting" @click="doExport">
            {{ exporting ? 'Exporting…' : 'Export OPML' }}
          </button>
        </div>
      </div>

      <p v-if="error" class="text-error text-sm">
        {{ error }}
      </p>

      <div v-if="result" class="text-sm bg-base-200 rounded-field p-3 flex flex-col gap-1">
        <p>
          <span class="font-medium text-success">{{ result.imported.length }} imported</span>
          <span v-if="result.skipped.length" class="text-base-content/60"> · {{ result.skipped.length }} already tracked</span>
          <span v-if="result.failed.length" class="text-error"> · {{ result.failed.length }} failed</span>
        </p>
        <details v-if="result.failed.length" class="mt-1">
          <summary class="cursor-pointer text-error">
            View failures
          </summary>
          <ul class="mt-1 pl-4 list-disc text-base-content/70">
            <li v-for="f in result.failed" :key="f.feed_url">
              <span class="font-mono text-xs">{{ f.feed_url }}</span> - {{ f.reason }}
            </li>
          </ul>
        </details>
      </div>
    </div>
  </div>
</template>
