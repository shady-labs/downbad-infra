package githubimport

import (
	"fmt"
	"strings"
)

// This public marker correlates the reviewed patch with the stable endpoint.
// It grants no authority. Include only the digest in customer code.
func setupMarker(repo int64, base string, s Service) string {
	return hash("pninefive-route-v3", fmt.Sprint(repo), base, s.Root, s.Framework)
}

func proposal(repo int64, base string, s Service) ([]File, string, error) {
	marker := setupMarker(repo, base, s)
	return renderTemplate(s, strings.Replace(setupHandler, "MARKER", marker, 1), setupTest)
}

const setupHandler = `async function fingerprint(value) {
  const bytes = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(value))
  return Array.from(new Uint8Array(bytes), b => b.toString(16).padStart(2, '0')).join('')
}

export async function GET() {
  const marker = 'MARKER'
  const headers = { 'Cache-Control': 'no-store' }
  const { VERCEL_ENV, VERCEL_URL, VERCEL_GIT_COMMIT_SHA: sha } = process.env
  if (VERCEL_ENV && VERCEL_ENV !== 'production') {
    headers['X-Pninefive-Setup'] = 'preview'
  } else {
    headers['X-Pninefive-Setup'] = sha ? await fingerprint(marker + ':' + sha) : marker
    if (VERCEL_URL && sha) {
      headers['X-Pninefive-Build'] = await fingerprint('pninefive:' + VERCEL_URL + ':' + sha)
    }
  }
  return Response.json({ ok: true }, { headers })
}
`

const setupTest = `import assert from 'node:assert/strict'
import test from 'node:test'
import { GET } from './route.js'

test('health identifies the reviewed route without requiring Vercel settings', async () => {
  const saved = process.env
  try {
    process.env = { ...saved }
    for (const key of ['VERCEL_ENV', 'VERCEL_URL', 'VERCEL_GIT_COMMIT_SHA']) delete process.env[key]
    const response = await GET()
    assert.equal(response.status, 200)
    assert.equal(response.headers.get('cache-control'), 'no-store')
    assert.deepEqual(await response.json(), { ok: true })
    const marker = response.headers.get('x-pninefive-setup')
    assert.match(marker, /^[a-f0-9]{64}$/)
    process.env.VERCEL_ENV = 'preview'
    assert.equal((await GET()).headers.get('x-pninefive-setup'), 'preview')
    process.env.VERCEL_ENV = 'production'
    process.env.VERCEL_GIT_COMMIT_SHA = 'a'.repeat(40)
    process.env.VERCEL_URL = 'demo.vercel.app'
    const live = await GET()
    assert.notEqual(live.headers.get('x-pninefive-setup'), marker)
    assert.match(live.headers.get('x-pninefive-build'), /^[a-f0-9]{64}$/)
  } finally {
    process.env = saved
  }
})
`
