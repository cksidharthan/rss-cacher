import type { ApiFeed, CreateFeedInput, OpmlImportResult } from './useApi'

export function useFeeds() {
  const feeds = useState<ApiFeed[]>('feeds_list', () => [])
  const loading = useState('feeds_loading', () => false)
  const error = useState('feeds_error', () => '')

  const api = useApi()
  const { token } = useAuth()

  async function refresh() {
    if (!token.value) return
    loading.value = true
    error.value = ''
    try {
      const { feeds: list } = await api.listFeeds(token.value)
      feeds.value = list
    } catch (e) {
      error.value = e instanceof Error ? e.message : 'Failed to load feeds.'
    } finally {
      loading.value = false
    }
  }

  async function add(input: CreateFeedInput) {
    if (!token.value) return
    const { feed } = await api.createFeed(token.value, input)
    feeds.value = [feed, ...feeds.value]
  }

  async function remove(name: string) {
    if (!token.value) return
    await api.deleteFeed(token.value, name)
    feeds.value = feeds.value.filter(f => f.name !== name)
  }

  async function exportOpml() {
    if (!token.value) return
    const blob = await api.exportOpml(token.value)
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = 'rss-cacher-feeds.opml'
    link.click()
    URL.revokeObjectURL(url)
  }

  async function importOpml(opml: string, validate: boolean): Promise<OpmlImportResult> {
    if (!token.value) throw new Error('Not authenticated.')
    const result = await api.importOpml(token.value, opml, validate)
    if (result.imported.length) {
      feeds.value = [...result.imported, ...feeds.value]
    }
    return result
  }

  return { feeds, loading, error, refresh, add, remove, exportOpml, importOpml }
}
