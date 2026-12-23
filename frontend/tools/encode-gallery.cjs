// Maintainer utility, never run during a normal build. Run after gallery-sources.cjs.
// Requires sharp and FFmpeg with libx264 on PATH (or set FFMPEG_PATH).
// node tools/encode-gallery.cjs [id ...] refreshes missing or selected renditions.
const fs = require('node:fs')
const path = require('node:path')
const { createHash } = require('node:crypto')
const { spawn } = require('node:child_process')
const sharp = require('sharp')
const { published } = require('./gallery-catalog.cjs')
const { sourceFile } = require('./gallery-sources.cjs')

sharp.concurrency(1)
sharp.cache(false)
const output = path.resolve(__dirname, '../public/assets/films')
const index = path.resolve(__dirname, '../src/components/video/workflows/filmAssets.json')
const entries = fs.existsSync(index) ? JSON.parse(fs.readFileSync(index, 'utf8')) : {}
const ids = process.argv.slice(2)
const hash = bytes => createHash('sha256').update(bytes).digest('hex').slice(0, 8)

async function inputFor(row) {
  const file = sourceFile(row)
  if (row.mediaType === 'video') return { args: ['-protocol_whitelist', 'file', '-i', file] }
  // Preserve the original WebP frame interval, including non-integer FPS.
  const img = sharp(file, { animated: true })
  const { width, pageHeight, pages, delay } = await img.metadata()
  if (!(pages > 1 && delay[0] > 0 && delay.every(ms => ms === delay[0]))) {
    throw Error('Expected an animated WebP with uniform frame timing')
  }
  return {
    args: ['-f', 'rawvideo', '-pix_fmt', 'rgb24', '-s', width + 'x' + pageHeight,
      '-framerate', '1000/' + delay[0], '-i', 'pipe:0'],
    pixels: await img.removeAlpha().raw().toBuffer(),
  }
}

async function encode(row, input, short) {
  const name = row.id + (short ? '-hover' : '')
  const tmp = path.join(path.dirname(sourceFile(row)), name + '.part.mp4')
  const size = short ? 384 : 960
  const scale = "scale='min(" + size + ",iw)':'min(" + size +
    ",ih)':force_original_aspect_ratio=decrease:force_divisible_by=2,setsar=1"
  const args = [
    '-hide_banner', '-v', 'error', '-nostdin', '-y', '-threads', '1', '-filter_threads', '1',
    ...input.args, '-map', '0:v:0', '-map_metadata', '-1',
    ...(short ? ['-an', '-t', '3', '-vf', 'fps=15,' + scale]
      : ['-map', '0:a:0?', '-c:a', 'aac', '-b:a', '96k', '-vf', scale]),
    '-c:v', 'libx264', '-threads', '2', '-preset', 'veryfast', '-pix_fmt', 'yuv420p',
    '-crf', short ? '26' : '23', '-g', short ? '30' : '48',
    '-maxrate', short ? '240k' : '1200k', '-bufsize', short ? '320k' : '1800k',
    '-movflags', '+faststart', tmp,
  ]
  await new Promise((resolve, reject) => {
    const ff = spawn(process.env.FFMPEG_PATH || 'ffmpeg', args, {
      windowsHide: true, stdio: ['pipe', 'ignore', 'inherit'],
    })
    ff.on('error', reject)
    ff.on('close', code => code === 0 ? resolve() : reject(Error('FFmpeg exit ' + code)))
    ff.stdin.on('error', err => {
      // FFmpeg closes the pipe early once a hover clip reaches three seconds.
      if (!short || !['EPIPE', 'EOF', 'ECONNRESET'].includes(err.code)) reject(err)
    })
    ff.stdin.end(input.pixels)
  })
  const bytes = fs.readFileSync(tmp)
  if (bytes.indexOf('moov') < 0 || bytes.indexOf('mdat') <= bytes.indexOf('moov')) {
    throw Error('Missing fast-start index')
  }
  const file = name + '-' + hash(bytes) + '.mp4'
  fs.renameSync(tmp, path.join(output, file))
  return file
}

async function main() {
  fs.mkdirSync(output, { recursive: true })
  for (const row of published) {
    const previous = entries[row.id]
    if (ids.length && !ids.includes(row.id)) continue
    if (!ids.length && previous?.source === row.video &&
      [previous.hover, previous.play].every(file => fs.existsSync(path.join(output, file)))) continue
    if (!fs.existsSync(sourceFile(row))) {
      console.warn('Missing source', row.id)
      process.exitCode = 1
      continue
    }
    try {
      const input = await inputFor(row)
      const hover = await encode(row, input, true)
      const play = await encode(row, input, false)
      entries[row.id] = { source: row.video, hover, play }
      console.log('Encoded', row.id)
    } catch (e) {
      console.error(row.id, e.message)
      process.exitCode = 1
    }
  }
  const manifest = Object.fromEntries(published.filter(r => entries[r.id]).map(r => [r.id, entries[r.id]]))
  fs.writeFileSync(index, JSON.stringify(manifest, null, 2) + '\n')
}
main().catch(e => { console.error(e.message); process.exitCode = 1 })
