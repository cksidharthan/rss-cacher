<script setup lang="ts">
import type { ApiFeed } from '../composables/useApi'

defineProps<{ feeds: ApiFeed[], loading: boolean }>()

const { remove } = useFeeds()

const deleting = ref<string | null>(null)
const error = ref('')

async function confirmDelete(name: string) {
  if (!confirm(`Stop tracking "${name}"? /rss/${name} will start returning 404.`)) return
  error.value = ''
  deleting.value = name
  try {
    await remove(name)
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Failed to delete feed.'
  } finally {
    deleting.value = null
  }
}

function statusBadge(status: string) {
  switch (status) {
    case 'success': return 'badge-success'
    case 'error': return 'badge-error'
    default: return 'badge-ghost'
  }
}

function formatTime(value: string) {
  if (!value) return '—'
  return new Date(value).toLocaleString()
}
</script>

<template>
  <div class="card bg-base-100 shadow-sm border border-base-300">
    <div class="card-body">
      <h2 class="card-title text-base">
        Feeds
        <span v-if="feeds.length" class="badge badge-ghost badge-sm font-normal">{{ feeds.length }}</span>
      </h2>

      <p v-if="loading" class="text-sm text-base-content/60 py-2">
        Loading…
      </p>

      <div v-else-if="!feeds.length" class="flex flex-col items-center gap-2 py-10 text-center">
        <div class="flex items-center justify-center size-10 rounded-full bg-base-200 text-base-content/40">
          <RssMark :size="18" />
        </div>
        <p class="text-sm text-base-content/60">
          No feeds configured yet - add one above.
        </p>
      </div>

      <ul v-else class="divide-y divide-base-200 -mx-2">
        <li
          v-for="feed in feeds" :key="feed.id"
          class="flex flex-col sm:flex-row sm:items-center gap-2 sm:gap-4 px-2 py-3 rounded-field hover:bg-base-200/60 transition-colors"
        >
          <div class="flex-1 min-w-0">
            <div class="flex items-center gap-2 flex-wrap">
              <a :href="feed.rss_path" target="_blank" class="link link-primary font-mono text-sm font-medium">{{ feed.name }}</a>
              <span class="badge badge-sm" :class="statusBadge(feed.last_status)">{{ feed.last_status || 'pending' }}</span>
              <span v-if="!feed.is_valid && feed.validated_at" class="badge badge-sm badge-error badge-outline">
                invalid format
              </span>
              <span v-if="feed.consecutive_failures > 0" class="text-xs text-error">
                {{ feed.consecutive_failures }} failing
              </span>
            </div>
            <a :href="feed.feed_url" target="_blank" class="block text-xs text-base-content/50 hover:underline truncate mt-0.5">
              {{ feed.feed_url }}
            </a>
          </div>

          <div class="flex items-center justify-between sm:justify-end gap-4 sm:w-56 shrink-0">
            <span class="text-xs text-base-content/50">{{ formatTime(feed.last_fetched_at) }}</span>
            <button
              class="btn btn-ghost btn-xs text-error" :disabled="deleting === feed.name"
              @click="confirmDelete(feed.name)"
            >
              {{ deleting === feed.name ? 'Deleting…' : 'Delete' }}
            </button>
          </div>
        </li>
      </ul>

      <p v-if="error" class="text-error text-sm mt-2">
        {{ error }}
      </p>
    </div>
  </div>
</template>
