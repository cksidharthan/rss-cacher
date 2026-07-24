// Thin fetch wrappers over the real backend (pkg/api/auth, pkg/api/v1/feeds,
// pkg/api/rss). The Nuxt app is served same-origin by the Go binary
// (pkg/ui), so plain relative paths work in both `nuxt dev` (proxied, see
// nuxt.config.ts) and the embedded build.

export interface ApiUser {
  id: string
  name: string
  email: string
  is_super_user: boolean
  is_verified: boolean
}

export interface ApiFeed {
  id: string
  name: string
  feed_url: string
  rss_path: string
  is_active: boolean
  last_status: string
  last_error: string
  consecutive_failures: number
  last_fetched_at: string
  last_success_at: string
  is_valid: boolean
  validated_at: string
}

export interface CreateFeedInput {
  name: string
  feedUrl: string
  validate: boolean
}

export interface OpmlOutcome {
  feed_url: string
  reason: string
}

export interface OpmlImportResult {
  imported: ApiFeed[]
  skipped: OpmlOutcome[]
  failed: OpmlOutcome[]
}

class ApiError extends Error {}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const res = await fetch(path, {
    ...init,
    headers: { 'Content-Type': 'application/json', ...init.headers },
  })

  if (!res.ok) {
    const body = await res.json().catch(() => null)
    throw new ApiError(body?.detail || body?.title || `Request failed (${res.status})`)
  }

  if (res.status === 204) return undefined as T

  return res.json() as Promise<T>
}

export function useApi() {
  const login = (username: string, password: string) =>
    request<{ token: string, user: ApiUser }>('/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    })

  const register = (name: string, username: string, password: string) =>
    request<{ token: string, user: ApiUser }>('/register', {
      method: 'POST',
      body: JSON.stringify({ name, username, password }),
    })

  const logout = (token: string) =>
    request<void>('/logout', {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    })

  const listFeeds = (token: string) =>
    request<{ feeds: ApiFeed[] }>('/feeds', {
      headers: { Authorization: `Bearer ${token}` },
    })

  const createFeed = (token: string, input: CreateFeedInput) =>
    request<{ feed: ApiFeed }>('/feeds', {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
      body: JSON.stringify({ name: input.name, feed_url: input.feedUrl, validate: input.validate }),
    })

  const deleteFeed = (token: string, name: string) =>
    request<void>(`/feeds/${encodeURIComponent(name)}`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${token}` },
    })

  const exportOpml = async (token: string) => {
    const res = await fetch('/opml/export', { headers: { Authorization: `Bearer ${token}` } })
    if (!res.ok) {
      const body = await res.json().catch(() => null)
      throw new ApiError(body?.detail || body?.title || `Export failed (${res.status})`)
    }
    return res.blob()
  }

  const importOpml = (token: string, opml: string, validate: boolean) =>
    request<OpmlImportResult>('/opml/import', {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
      body: JSON.stringify({ opml, validate }),
    })

  return { login, register, logout, listFeeds, createFeed, deleteFeed, exportOpml, importOpml }
}
