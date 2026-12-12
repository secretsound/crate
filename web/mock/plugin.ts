import type { IncomingMessage, ServerResponse } from 'node:http'
import type { Plugin } from 'vite'
import { resetDb } from './db'
import { formatSse, subscribe } from './events'
import { handleLogStream } from './reliability'
import { API_PREFIX, handle } from './handlers'

export interface CrateMockOptions {
  /** Start in first-run mode: no users, no session. */
  needsSetup?: boolean
  /** Artificial latency range for non-SSE responses, in ms. Use [0, 0] to disable. */
  latency?: [number, number]
}

const PING_MS = 15_000

function readBody(req: IncomingMessage): Promise<Buffer> {
  return new Promise((resolve, reject) => {
    const chunks: Buffer[] = []
    req.on('data', (c: Buffer) => chunks.push(c))
    req.on('end', () => resolve(Buffer.concat(chunks)))
    req.on('error', reject)
  })
}

async function toRequest(req: IncomingMessage): Promise<Request> {
  const headers = new Headers()
  for (const [key, value] of Object.entries(req.headers)) {
    if (value === undefined) continue
    for (const v of Array.isArray(value) ? value : [value]) headers.append(key, v)
  }
  const method = req.method ?? 'GET'
  const url = new URL(req.url ?? '/', `http://${req.headers.host ?? 'localhost'}`)
  const body = method === 'GET' || method === 'HEAD' ? undefined : await readBody(req)
  return new Request(url, {
    method,
    headers,
    body: body && body.length > 0 ? new Uint8Array(body) : undefined,
  })
}

async function writeResponse(res: ServerResponse, response: Response): Promise<void> {
  res.statusCode = response.status
  response.headers.forEach((value, key) => res.setHeader(key, value))
  const body = response.body ? Buffer.from(await response.arrayBuffer()) : null
  res.end(body)
}

function handleSse(req: IncomingMessage, res: ServerResponse): void {
  res.writeHead(200, {
    'Content-Type': 'text/event-stream',
    'Cache-Control': 'no-cache',
    Connection: 'keep-alive',
    'X-Accel-Buffering': 'no',
  })
  res.flushHeaders()
  res.write(': connected\n\n')
  const unsubscribe = subscribe((e) => res.write(formatSse(e)))
  const ping = setInterval(() => res.write(': ping\n\n'), PING_MS)
  const close = () => {
    clearInterval(ping)
    unsubscribe()
  }
  req.on('close', close)
  res.on('error', close)
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

export function crateMock(opts: CrateMockOptions = {}): Plugin {
  const [minLatency, maxLatency] = opts.latency ?? [120, 250]
  return {
    name: 'crate-mock',
    apply: 'serve',
    configureServer(server) {
      resetDb({ needsSetup: opts.needsSetup })
      server.config.logger.info(
        `  \x1b[35m➜\x1b[0m  Crate mock API enabled at ${API_PREFIX}${opts.needsSetup ? ' (setup mode)' : ' (user: demo / any password)'}`,
      )
      server.middlewares.use((req, res, next) => {
        const url = req.url ?? ''
        if (!url.startsWith(`${API_PREFIX}/`)) return next()
        if (req.method === 'GET' && url.split('?')[0] === `${API_PREFIX}/events`) return handleSse(req, res)
        if (req.method === 'GET' && url.split('?')[0] === `${API_PREFIX}/logs/stream`) return handleLogStream(req, res)
        void (async () => {
          try {
            const request = await toRequest(req)
            const response = await handle(request)
            const delay = minLatency + Math.random() * Math.max(0, maxLatency - minLatency)
            if (delay > 0) await sleep(delay)
            await writeResponse(res, response)
          } catch (e) {
            server.config.logger.error(`[crate-mock] ${e instanceof Error ? e.stack : String(e)}`)
            if (!res.headersSent) {
              res.statusCode = 500
              res.setHeader('Content-Type', 'application/json')
            }
            res.end(JSON.stringify({ error: { code: 'internal', message: 'Mock server error' } }))
          }
        })()
      })
    },
  }
}
