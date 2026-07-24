<script setup lang="ts">
const { authed, user, restore, logout } = useAuth()
const { feeds, loading, error, refresh } = useFeeds()

onMounted(async () => {
  restore()
  if (authed.value) await refresh()
})

watch(authed, async (isAuthed) => {
  if (isAuthed) await refresh()
})
</script>

<template>
  <AuthScreen v-if="!authed" />
  <div v-else class="min-h-screen bg-base-200">
    <header class="sticky top-0 z-10 bg-base-100/80 backdrop-blur border-b border-base-300">
      <div class="max-w-3xl mx-auto flex items-center gap-3 px-4 py-3">
        <div class="flex items-center justify-center size-8 rounded-xl bg-primary text-primary-content shrink-0">
          <RssMark :size="16" />
        </div>
        <span class="font-semibold tracking-tight">rss-cacher</span>
        <div class="flex-1" />
        <span class="text-sm text-base-content/60 hidden sm:inline">{{ user?.email }}</span>
        <button class="btn btn-ghost btn-sm" @click="logout">
          Logout
        </button>
      </div>
    </header>

    <main class="max-w-3xl mx-auto p-4 flex flex-col gap-4">
      <AddFeedForm @added="refresh" />
      <OpmlActions />
      <p v-if="error" class="text-error text-sm">
        {{ error }}
      </p>
      <FeedList :feeds="feeds" :loading="loading" />
    </main>
  </div>
</template>
