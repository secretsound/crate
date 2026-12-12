import { describe, expect, it } from 'vitest'
import { absoluteUrl, webcalUrl } from './feed-url'

describe('feed urls', () => {
  it('prefixes the origin', () => {
    expect(absoluteUrl('/crate/cal/abc.ics', 'https://docs.example')).toBe('https://docs.example/crate/cal/abc.ics')
  })
  it('builds webcal links for http and https origins', () => {
    expect(webcalUrl('/cal/abc.ics', 'https://docs.example')).toBe('webcal://docs.example/cal/abc.ics')
    expect(webcalUrl('/cal/abc.ics', 'http://localhost:8080')).toBe('webcal://localhost:8080/cal/abc.ics')
  })
})
