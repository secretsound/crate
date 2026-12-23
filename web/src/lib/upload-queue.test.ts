import { describe, expect, it } from 'vitest'
import { ApiError } from '@/api'
import {
  afterSendFailure,
  backoffMs,
  flushWaiting,
  isNetworkFailure,
  memoryUploadQueue,
  planIncoming,
  promoteRetryable,
  recoverInterrupted,
  type UploadQueueRecord,
} from './upload-queue'

function record(patch: Partial<UploadQueueRecord> = {}): UploadQueueRecord {
  return {
    id: 'a',
    filename: 'scan.jpg',
    mime: 'image/jpeg',
    size: 4,
    folderId: null,
    status: 'waiting',
    retryable: true,
    attempts: 0,
    createdAt: 1,
    blob: new Blob(['file'], { type: 'image/jpeg' }),
    ...patch,
  }
}

describe('planIncoming', () => {
  it('sends immediately while online and stores while offline', () => {
    expect(planIncoming(true)).toBe('send')
    expect(planIncoming(false)).toBe('enqueue')
  })
})

describe('isNetworkFailure', () => {
  it('recognises a dropped connection and ignores server responses', () => {
    expect(isNetworkFailure(new ApiError(0, 'network_error', 'Network error'))).toBe(true)
    expect(isNetworkFailure(new ApiError(503, 'http_503', 'unavailable'))).toBe(false)
    expect(isNetworkFailure(new ApiError(400, 'bad_request', 'no'))).toBe(false)
    expect(isNetworkFailure(new TypeError('Failed to fetch'))).toBe(true)
    expect(isNetworkFailure(new TypeError('Cannot read properties of undefined'))).toBe(false)
    expect(isNetworkFailure(new Error('nope'))).toBe(false)
  })
})

describe('afterSendFailure', () => {
  const network = new ApiError(0, 'network_error', 'Network error')

  it('waits quietly while the browser is offline', () => {
    expect(afterSendFailure(false, network)).toEqual({ status: 'waiting', retryable: true, scheduleRetry: false })
  })

  it('schedules a retry when the network fails but the browser still looks online', () => {
    expect(afterSendFailure(true, network)).toEqual({ status: 'failed', retryable: true, scheduleRetry: true })
  })

  it('does not retry a response from the server', () => {
    expect(afterSendFailure(true, new ApiError(422, 'invalid', 'bad file'))).toEqual({
      status: 'failed',
      retryable: false,
      scheduleRetry: false,
    })
  })
})

describe('backoffMs', () => {
  it('backs off and then stays capped', () => {
    expect(backoffMs(1)).toBe(2_000)
    expect(backoffMs(2)).toBe(5_000)
    expect(backoffMs(3)).toBe(15_000)
    expect(backoffMs(4)).toBe(30_000)
    expect(backoffMs(9)).toBe(30_000)
  })
})

describe('queue persistence', () => {
  it('keeps the file bytes for a later reader', async () => {
    const rows = new Map<string, UploadQueueRecord>()
    const first = memoryUploadQueue(rows)
    await first.put(record({ id: 'later', filename: 'page.jpg', createdAt: 5 }))
    await first.put(record({ id: 'sooner', filename: 'cover.jpg', createdAt: 2 }))

    const second = memoryUploadQueue(rows)
    const listed = await second.list()
    expect(listed.map((item) => item.id)).toEqual(['sooner', 'later'])
    expect(listed.map((item) => item.filename)).toEqual(['cover.jpg', 'page.jpg'])
    expect(await listed[0]?.blob.text()).toBe('file')

    await second.patch('sooner', { status: 'failed', error: 'down', attempts: 1 })
    const again = await memoryUploadQueue(rows).list()
    expect(again.find((item) => item.id === 'sooner')).toMatchObject({ status: 'failed', error: 'down', attempts: 1 })
    expect(await again[0]?.blob.text()).toBe('file')
  })

  it('clears an error when the patch says so, and still keeps the blob', async () => {
    const db = memoryUploadQueue()
    await db.put(record({ error: 'down' }))
    await db.patch('a', { status: 'waiting', error: undefined })
    const [item] = await db.list()
    expect(item?.error).toBeUndefined()
    expect(item?.status).toBe('waiting')
    expect(await item?.blob.text()).toBe('file')
  })
})

describe('flushWaiting', () => {
  it('does not send while offline and does not drop the file', async () => {
    const db = memoryUploadQueue()
    await db.put(record())
    let calls = 0
    const result = await flushWaiting(db, {
      online: () => false,
      send: async () => {
        calls++
      },
    })
    expect(calls).toBe(0)
    expect(result.sent).toEqual([])
    expect(await db.list()).toHaveLength(1)
  })

  it('removes files only after they send', async () => {
    const db = memoryUploadQueue()
    await db.put(record({ id: 'a', createdAt: 1 }))
    await db.put(record({ id: 'b', filename: 'b.jpg', createdAt: 2 }))
    const sent: string[] = []
    const result = await flushWaiting(db, {
      online: () => true,
      send: async (item) => {
        sent.push(item.id)
      },
    })
    expect(sent).toEqual(['a', 'b'])
    expect(result.sent).toEqual(['a', 'b'])
    expect(await db.list()).toEqual([])
  })

  it('keeps a network failure and still sends the next file', async () => {
    const db = memoryUploadQueue()
    await db.put(record({ id: 'a', createdAt: 1 }))
    await db.put(record({ id: 'b', createdAt: 2 }))
    const sent: string[] = []
    const seen: string[] = []
    const result = await flushWaiting(db, {
      online: () => true,
      onItem: (item) => seen.push(`${item.id}:${item.status}`),
      send: async (item) => {
        if (item.id === 'a') throw new ApiError(0, 'network_error', 'Network error')
        sent.push(item.id)
      },
    })
    expect(sent).toEqual(['b'])
    expect(result.sent).toEqual(['b'])
    expect(result.retry).toEqual({ attempts: 1 })
    const left = await db.list()
    expect(left).toHaveLength(1)
    expect(left[0]).toMatchObject({ id: 'a', status: 'failed', retryable: true, attempts: 1 })
    expect(seen).toContain('a:sending')
    expect(seen).toContain('a:failed')
  })

  it('does not retry a server error on its own', async () => {
    const db = memoryUploadQueue()
    await db.put(record())
    let calls = 0
    const result = await flushWaiting(db, {
      online: () => true,
      send: async () => {
        calls++
        throw new ApiError(400, 'bad_request', 'no')
      },
    })
    expect(calls).toBe(1)
    expect(result.retry).toBeNull()
    expect(result.sent).toEqual([])
    const [item] = await db.list()
    expect(item).toMatchObject({ status: 'failed', retryable: false, attempts: 1, error: 'no' })
  })

  it('goes back to waiting when the connection drops mid-send', async () => {
    const db = memoryUploadQueue()
    await db.put(record())
    let online = true
    const result = await flushWaiting(db, {
      online: () => online,
      send: async () => {
        online = false
        throw new ApiError(0, 'network_error', 'Network error')
      },
    })
    expect(result.retry).toBeNull()
    const [item] = await db.list()
    expect(item).toMatchObject({ status: 'waiting', retryable: true, attempts: 1 })
  })

  it('sends a retryable failure only after it is promoted', async () => {
    const db = memoryUploadQueue()
    await db.put(record({ status: 'failed', retryable: true, attempts: 1, error: 'down' }))
    let calls = 0
    await flushWaiting(db, {
      online: () => true,
      send: async () => {
        calls++
      },
    })
    expect(calls).toBe(0)
    expect(await db.list()).toHaveLength(1)

    expect(await promoteRetryable(db)).toBe(1)
    await flushWaiting(db, {
      online: () => true,
      send: async () => {
        calls++
      },
    })
    expect(calls).toBe(1)
    expect(await db.list()).toEqual([])
  })

  it('does not promote a failure the server rejected', async () => {
    const db = memoryUploadQueue()
    await db.put(record({ status: 'failed', retryable: false, attempts: 1 }))
    expect(await promoteRetryable(db)).toBe(0)
    const [item] = await db.list()
    expect(item?.status).toBe('failed')
  })
})

describe('recoverInterrupted', () => {
  it('retries a send that was in flight when the page closed', async () => {
    const db = memoryUploadQueue()
    await db.put(record({ id: 'mid', status: 'sending' }))
    await db.put(record({ id: 'bad', status: 'failed', retryable: false, createdAt: 2 }))
    await recoverInterrupted(db)
    const items = await db.list()
    expect(items.find((item) => item.id === 'mid')?.status).toBe('waiting')
    expect(items.find((item) => item.id === 'bad')?.status).toBe('failed')
  })
})
