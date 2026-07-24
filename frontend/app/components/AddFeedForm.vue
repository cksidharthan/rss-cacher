<script setup lang="ts">
const emit = defineEmits<{ added: [] }>()

const { add } = useFeeds()

const name = ref('')
const feedUrl = ref('')
const validate = ref(true)
const loading = ref(false)
const error = ref('')

async function submit() {
  error.value = ''
  loading.value = true
  try {
    await add({ name: name.value.trim(), feedUrl: feedUrl.value.trim(), validate: validate.value })
    name.value = ''
    feedUrl.value = ''
    emit('added')
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Failed to add feed.'
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <form class="card bg-base-100 shadow-sm border border-base-300" @submit.prevent="submit">
    <div class="card-body gap-3">
      <h2 class="card-title text-base">
        Add a feed
      </h2>

      <div class="flex flex-col sm:flex-row gap-3">
        <label class="form-control w-full sm:w-48">
          <span class="label-text mb-1 text-sm font-medium">Name</span>
          <input
            v-model="name" type="text" class="input input-bordered w-full" placeholder="neovim"
            pattern="^[a-z0-9]([a-z0-9-]*[a-z0-9])?$" title="lowercase letters, numbers, and hyphens only" required
          >
        </label>

        <label class="form-control flex-1">
          <span class="label-text mb-1 text-sm font-medium">Feed URL</span>
          <input
            v-model="feedUrl" type="url" class="input input-bordered w-full"
            placeholder="https://www.reddit.com/r/neovim.rss" required
          >
        </label>
      </div>

      <div class="flex items-center justify-between flex-wrap gap-3">
        <label class="label cursor-pointer gap-2 px-0">
          <input v-model="validate" type="checkbox" class="checkbox checkbox-sm">
          <span class="label-text text-sm">Validate before adding</span>
        </label>

        <button type="submit" class="btn btn-primary btn-sm" :disabled="loading">
          {{ loading ? 'Adding…' : 'Add feed' }}
        </button>
      </div>

      <p v-if="error" class="text-error text-sm">
        {{ error }}
      </p>
      <p class="text-xs text-base-content/50">
        <template v-if="validate">
          The feed is fetched once and checked before saving. Served at <code>/rss/&lt;name&gt;</code>.
        </template>
        <template v-else>
          Saved immediately - the background scheduler validates it on its next cycle.
        </template>
      </p>
    </div>
  </form>
</template>
