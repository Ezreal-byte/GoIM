import { createServer } from 'node:http'
import { readFile } from 'node:fs/promises'
import { extname } from 'node:path'
import { buildWebsite } from './website-build.mjs'

const output = new URL('../website/', import.meta.url)

const types = {
  '.html': 'text/html; charset=utf-8', '.css': 'text/css; charset=utf-8',
  '.js': 'text/javascript', '.mjs': 'text/javascript', '.json': 'application/json',
  '.svg': 'image/svg+xml', '.png': 'image/png', '.webp': 'image/webp', '.woff2': 'font/woff2'
}
const port = Number(process.env.PORT || 4173)
await buildWebsite()
createServer(async (req, res) => {
  try {
    let path = new URL(req.url, 'http://localhost').pathname
    if (!extname(path) && !path.endsWith('/')) {
      res.writeHead(302, { Location: './' + path.split('/').pop() + '/' }).end()
      return
    }
    if (path.endsWith('/')) path += 'index.html'
    const url = new URL('.' + path, output)
    if (!url.href.startsWith(output.href)) throw new Error('Invalid path')
    const file = await readFile(url)
    res.writeHead(200, { 'Content-Type': types[extname(path)] || 'text/plain', 'Cache-Control': 'no-store' })
    res.end(file)
  } catch {
    res.writeHead(404).end('Not found')
  }
}).listen(port, '127.0.0.1', () => console.log(`GoIM → http://127.0.0.1:${port}/`))
