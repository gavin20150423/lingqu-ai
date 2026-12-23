// Optional maintainer command. Only fetch public, revision-pinned media already
// listed in the gallery. No application credentials, uploads or user URLs.
// node tools/gallery-sources.cjs [id ...]   (requires curl)
const fs = require('node:fs')
const path = require('node:path')
const { promisify } = require('node:util')
const run = promisify(require('node:child_process').execFile)
const { published } = require('./gallery-catalog.cjs')

function sourceFile(row) {
  const url = new URL(row.video)
  const rev = url.pathname.split('/')[3]
  if (!/^[a-f0-9]{40}$/.test(rev) || !/^[\w.-]+$/.test(row.id)) throw Error('Invalid source')
  return path.resolve(__dirname, '../.cache/gallery', rev, row.id + path.extname(url.pathname))
}

async function fetchSource(row) {
  const file = sourceFile(row)
  if (fs.existsSync(file)) return
  fs.mkdirSync(path.dirname(file), { recursive: true })
  const tmp = file + '.part'
  for (const url of [row.video, row.mirror]) {
    const origin = new URL(url).origin
    if (!['https://raw.githubusercontent.com', 'https://cdn.jsdelivr.net'].includes(origin)) {
      throw Error('Invalid media host')
    }
    try {
      await run('curl', ['-q', '-fsS', '--connect-timeout', '10', '--max-time', '90',
        '--max-filesize', '100000000', '--output', tmp, url], { windowsHide: true })
      const bytes = fs.readFileSync(tmp)
      if (row.mediaType === 'video' ? bytes.toString('ascii', 4, 8) !== 'ftyp'
        : bytes.toString('ascii', 8, 12) !== 'WEBP') throw Error('Unexpected media type')
      fs.renameSync(tmp, file)
      console.log('Cached', row.id, bytes.length)
      return
    } catch (err) {
      fs.rmSync(tmp, { force: true })
      console.warn(row.id, origin, err.stderr?.trim() || err.message)
    }
  }
  process.exitCode = 1
}

async function main() {
  const ids = process.argv.slice(2)
  const queue = published.filter(row => !ids.length || ids.includes(row.id))
  async function worker() {
    while (queue.length) await fetchSource(queue.shift())
  }
  await Promise.all([worker(), worker()])
}

if (require.main === module) main().catch(err => { console.error(err.message); process.exitCode = 1 })
module.exports = { sourceFile }
