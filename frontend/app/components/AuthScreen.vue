<script setup lang="ts">
const mode = ref<'login' | 'signup'>('login')
const name = ref('')
const email = ref('')
const password = ref('')
const loading = ref(false)
const error = ref('')

const { login, register } = useAuth()

const isSignup = computed(() => mode.value === 'signup')

async function submit() {
  error.value = ''
  loading.value = true
  try {
    if (isSignup.value) await register(name.value, email.value, password.value)
    else await login(email.value, password.value)
  } catch (e) {
    error.value = e instanceof Error ? e.message : 'Something went wrong. Please try again.'
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="min-h-screen flex items-center justify-center bg-base-200 px-4 py-12">
    <div class="w-full max-w-sm">
      <div class="flex flex-col items-center gap-2 mb-8">
        <div class="flex items-center justify-center size-12 rounded-2xl bg-primary text-primary-content">
          <RssMark :size="24" />
        </div>
        <h1 class="text-xl font-semibold tracking-tight">
          rss-cacher
        </h1>
        <p class="text-sm text-base-content/60">
          {{ isSignup ? 'Create an account to manage cached feeds.' : 'Sign in to manage cached feeds.' }}
        </p>
      </div>

      <form class="card bg-base-100 shadow-sm border border-base-300" @submit.prevent="submit">
        <div class="card-body gap-3">
          <label v-if="isSignup" class="form-control">
            <span class="label-text mb-1 text-sm font-medium pb-1">Name</span>
            <input v-model="name" type="text" class="input input-bordered w-full" placeholder="Jane Doe" required>
          </label>

          <label class="form-control">
            <span class="label-text mb-1 text-sm font-medium pb-1">Email</span>
            <input v-model="email" type="email" class="input input-bordered w-full" placeholder="you@example.com" required>
          </label>

          <label class="form-control">
            <span class="label-text mb-1 text-sm font-medium pb-1">Password</span>
            <input v-model="password" type="password" class="input input-bordered w-full" placeholder="••••••••" minlength="8" required>
          </label>

          <p v-if="error" class="text-error text-sm pb-1">
            {{ error }}
          </p>

          <button type="submit" class="btn btn-primary w-full mt-1" :disabled="loading">
            {{ loading ? 'Please wait…' : isSignup ? 'Create account' : 'Sign in' }}
          </button>
        </div>
      </form>

      <p class="text-sm text-center text-base-content/60 mt-6">
        <template v-if="isSignup">
          Already have an account?
          <a class="link link-primary" @click="mode = 'login'">Sign in</a>
        </template>
        <template v-else>
          New here?
          <a class="link link-primary" @click="mode = 'signup'">Create an account</a>
        </template>
      </p>
    </div>
  </div>
</template>
