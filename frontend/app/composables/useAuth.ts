// Real auth against the backend (pkg/api/auth). Token + user are persisted
// to localStorage so a reload doesn't bounce back to the auth screen.

import type { ApiUser } from './useApi'

const TOKEN_KEY = 'rss_cacher_token'
const USER_KEY = 'rss_cacher_user'

export function useAuth() {
  const token = useState<string | null>('auth_token', () => null)
  const user = useState<ApiUser | null>('auth_user', () => null)
  const authed = computed(() => !!token.value)

  const api = useApi()

  function restore() {
    if (token.value) return
    const storedToken = localStorage.getItem(TOKEN_KEY)
    const storedUser = localStorage.getItem(USER_KEY)
    if (storedToken && storedUser) {
      token.value = storedToken
      user.value = JSON.parse(storedUser)
    }
  }

  function persist(t: string, u: ApiUser) {
    token.value = t
    user.value = u
    localStorage.setItem(TOKEN_KEY, t)
    localStorage.setItem(USER_KEY, JSON.stringify(u))
  }

  function clear() {
    token.value = null
    user.value = null
    localStorage.removeItem(TOKEN_KEY)
    localStorage.removeItem(USER_KEY)
  }

  async function login(email: string, password: string) {
    const { token: t, user: u } = await api.login(email, password)
    persist(t, u)
  }

  async function register(name: string, email: string, password: string) {
    const { token: t, user: u } = await api.register(name, email, password)
    persist(t, u)
  }

  async function logout() {
    if (token.value) {
      await api.logout(token.value).catch(() => {})
    }
    clear()
  }

  return { token, user, authed, restore, login, register, logout }
}
