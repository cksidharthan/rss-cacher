import tailwindcss from "@tailwindcss/vite";

// https://nuxt.com/docs/api/configuration/nuxt-config
export default defineNuxtConfig({
  compatibilityDate: '2025-07-15',
  devtools: { enabled: true },
  app: {
    head: {
      title: 'rss-cacher',
    },
  },
  vite: {
    plugins: [tailwindcss() as any],
    server: {
      // Proxy API calls to the Go backend during `nuxt dev` so the UI can be
      // developed without rebuilding/embedding the Go binary each time.
      proxy: {
        '/feeds': 'http://localhost:8080',
        '/rss': 'http://localhost:8080',
        '/login': 'http://localhost:8080',
        '/register': 'http://localhost:8080',
        '/logout': 'http://localhost:8080',
      },
    },
  },
  css: ['~/assets/css/main.css'],

  nitro: {
    preset: 'static',
    output: {
      // Output static files into frontend/dist so that frontend/embed.go
      // can embed them into the Go binary via //go:embed.
      publicDir: 'dist',
    },
  },
})
