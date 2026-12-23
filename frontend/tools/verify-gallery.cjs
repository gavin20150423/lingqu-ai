// node tools/verify-gallery.cjs [https://media.example.com]
// Without an origin this checks only the local deployment files.
const fs = require('node:fs')
const path = require('node:path')
const { createHash } = require('node:crypto')
const assert = require('node:assert/strict')
const { published } = require('./gallery-catalog.cjs')
const assets = require('../src/components/video/workflows/filmAssets.json')
const dir = path.resolve(__dirname, '../public/assets/films')
const origin = process.argv[2] ? new URL(process.argv[2]) : undefined
if (origin) {
  assert(['https:', 'http:'].includes(origin.protocol))
  assert(!origin.username && !origin.password && origin.pathname === '/' && !origin.search && !origin.hash)
  if (origin.protocol === 'http:') assert(['localhost', '127.0.0.1'].includes(origin.hostname))
}

async function checkRange(name, bytes) {
  const url = new URL('/assets/films/' + name, origin)
  const res = await fetch(url, {
    redirect: 'error', signal: AbortSignal.timeout(15000),
    headers: { Range: 'bytes=0-1023', 'Accept-Encoding': 'identity' },
  })
  assert.equal(res.status, 206, 'Range failed for ' + name + ', HTTP ' + res.status)
  assert.match(res.headers.get('content-type') || '', /^video\/mp4/i)
  assert.equal(res.headers.get('content-range'), 'bytes 0-1023/' + bytes.length)
  assert.ok(Buffer.from(await res.arrayBuffer()).equals(bytes.subarray(0, 1024)), 'Content mismatch for ' + name)
}

async function main() {
  const files = new Set()
  let total = 0
  for (const row of published) {
    const entry = assets[row.id]
    assert.equal(entry?.source, row.video, 'Missing or stale file for ' + row.id)
    for (const name of [entry.hover, entry.play]) {
      assert.match(name, /^[\w.-]+-[a-f0-9]{8}\.mp4$/)
      const bytes = fs.readFileSync(path.join(dir, name))
      assert.equal(createHash('sha256').update(bytes).digest('hex').slice(0, 8), name.slice(-12, -4))
      assert.ok(bytes.indexOf('moov') > 0 && bytes.indexOf('moov') < bytes.indexOf('mdat'), 'Fast-start missing in ' + name)
      files.add(name)
      total += bytes.length
      if (origin) await checkRange(name, bytes)
    }
  }
  assert.equal(files.size, published.length * 2)
  assert.deepEqual(new Set(fs.readdirSync(dir)), files, 'Unexpected files in the media directory')
  console.log('Verified', files.size, 'files,', total, 'bytes.', origin ? 'Range requests OK.' : 'Local checks only.')
}

main().catch(error => { console.error(error.message); process.exitCode = 1 })
