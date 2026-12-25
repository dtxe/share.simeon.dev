import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

// Keep one source HTML file. Caddy selects the shell at runtime so toggling
// discovery needs no rebuild. Vite's development server makes the same choice.
function agentDiscovery(): Plugin {
  const enabled = /^(1|true|True|TRUE|t|T)$/.test(process.env.AGENT_ENABLED ?? '')
  const withoutGuide = (html: string) => html.replace(/<link [^>]*href="\/agent\.md"[^>]*>|<noscript data-agent-guide>[\s\S]*?<\/noscript>/g, '')
  return {
    name: 'share-agent-discovery',
    enforce: 'post',
    configureServer(server) {
      if (!enabled) return
      server.middlewares.use((req, res, next) => {
        if (/^\/(?:index\.html|edit\/[^?]*)?(?:\?|$)/.test(req.url ?? '')) {
          res.setHeader('Link', '</agent.md>; rel="describedby"; type="text/markdown"')
        }
        next()
      })
    },
    transformIndexHtml(html, ctx) {
      if (ctx.server && !enabled) return withoutGuide(html)
    },
    generateBundle(_, bundle) {
      const entry = bundle['index.html']
      if (entry?.type !== 'asset' || typeof entry.source !== 'string') this.error('Missing Share HTML entry')
      const source = withoutGuide(entry.source)
      if (source.includes('/agent.md') || source.includes('/llms.txt')) this.error('Agent discovery leaked into disabled HTML')
      this.emitFile({ type: 'asset', fileName: 'index-disabled.html', source })
    },
  }
}

export default defineConfig({
  plugins: [react(), tailwindcss(), agentDiscovery()],
  server: {
    host: true,
    port: 5173,
    proxy: {
      '^/(agent\\.md|llms\\.txt)(\\?|$)': 'http://backend:8080',
      '/api': {
        target: 'http://backend:8080',
        changeOrigin: true,
      },
    },
  },
})
