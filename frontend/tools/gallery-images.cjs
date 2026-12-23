// Stage only reviewed, public artwork. Do not walk the build directory or accept
// user input paths. The generated JSON maps each public key to immutable bytes.
const fs = require('node:fs')
const path = require('node:path')
const { createHash } = require('node:crypto')
const assert = require('node:assert/strict')
const { published, featured } = require('./gallery-catalog.cjs')

const root = path.resolve(__dirname, '..')
const manifest = path.join(root, 'src/assets/galleryImages.json')
const output = path.join(root, '.cache/r2-pictures/assets/images')
const entries = {}
const sources = new Map()
let total = 0
function add(key, source) {
  assert.match(key, /^(home|film|posters|brand)\/[\w.-]+\.(webp|png|svg)$/)
  const data = fs.readFileSync(path.join(root, source))
  sources.set(key, source)
  const hash = createHash('sha256').update(data).digest('hex').slice(0, 12)
  entries[key] = key.replace(/\.(webp|png|svg)$/, '-' + hash + '.$1')
  total += data.length
}

for (const group of ['home', 'film']) {
  for (const name of fs.readdirSync(path.join(root, 'public/brand', group)).sort()) {
    if (name.endsWith('.webp')) add(group + '/' + name, 'public/brand/' + group + '/' + name)
  }
}
for (const id of [...published.map(f => f.id), ...featured.map(f => 'hero-' + f.id)]) {
  add('posters/' + id + '.webp', 'src/assets/video-posters/' + id + '.webp')
}
add('brand/mark.svg', 'src/components/home/mark.svg')
add('brand/lingqu-ai-logo.svg', 'public/brand/lingqu-ai-logo.svg')
add('brand/auth-login-panel-generated.png', 'public/brand/auth-login-panel-generated.png')

async function verify(origin) {
  const queue = Object.entries(entries)
  let hits = 0
  async function worker() {
    while (queue.length) {
      const [key, file] = queue.shift()
      const url = 'https://media.gavinteam.online/assets/images/' + file
      for (let attempt = 1; ; attempt++) {
        try {
          const res = await fetch(url, { headers: { Origin: origin }, redirect: 'error', signal: AbortSignal.timeout(20000) })
          assert.equal(res.status, 200, key + ' HTTP ' + res.status)
          assert.match(res.headers.get('content-type') || '', /^image\//)
          assert.equal(res.headers.get('access-control-allow-origin'), origin, key + ' CORS for ' + origin)
          const bytes = Buffer.from(await res.arrayBuffer())
          const hash = createHash('sha256').update(bytes).digest('hex').slice(0, 12)
          assert.ok(file.includes('-' + hash + '.'), key + ' digest mismatch')
          if (res.headers.get('cf-cache-status') === 'HIT') hits++
          break
        } catch (e) {
          if (attempt >= 3) throw e
        }
      }
    }
  }
  await Promise.all([worker(), worker()])
  console.log('Verified', Object.keys(entries).length, 'images,', hits, 'cache hits for', origin)
}

if (process.argv[2] === '--verify') {
  assert.deepEqual(JSON.parse(fs.readFileSync(manifest, 'utf8')), entries)
  verify(process.argv[3] || 'https://cdn.gavinteam.online').catch(e => { console.error(e.message); process.exitCode = 1 })
} else {
  for (const [key, file] of Object.entries(entries)) {
    const target = path.join(output, file)
    fs.mkdirSync(path.dirname(target), { recursive: true })
    fs.copyFileSync(path.join(root, sources.get(key)), target)
  }
  fs.writeFileSync(manifest, JSON.stringify(entries, null, 2) + '\n')
  console.log('Staged', Object.keys(entries).length, 'public images,', total, 'bytes.')
}
