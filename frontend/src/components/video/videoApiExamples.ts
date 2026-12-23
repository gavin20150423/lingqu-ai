import { operations, type Endpoint, type Language } from './videoApiReference'
import type { CreateVideoRequest } from '@/api/video'

const jobId = 'vidjob_…'
const statusUrl = '/v1/videos/jobs/' + jobId
const mediaId = 'vidmedia_…'
const rate = {
  resolution: '720p', billing_unit: 'per_second', unit_price: '0.15',
  audio_unit_price: '0', currency: 'USD', reference_video_multiplier: 1.5,
}
const model = {
  id: 'YOUR_MODEL_ID', resolutions: ['720p'], durations: [5], aspect_ratios: ['16:9'],
  price_offers: [{ ...rate, durations: [5], aspect_ratios: ['16:9'] }],
  pricing_variants: [rate],
}
const accepted = { job_id: jobId, status: 'pending', status_url: statusUrl }
const recorded = {
  ...accepted, model: model.id, resolution: '720p', duration: 5, aspect_ratio: '16:9',
  amount: '0.75000000', currency: 'USD', created_at: '2026-01-01T08:00:00Z',
  updated_at: '2026-01-01T08:00:40Z', finished_at: '2026-01-01T08:00:40Z',
}
export const invalidRequest = JSON.stringify({
  error: { type: 'invalid_request_error', code: 'VIDEO_REQUEST_INVALID', message: 'video request is invalid' },
}, null, 2)
export const failedJob = JSON.stringify({
  ...recorded, status: 'failed', settlement_status: 'released',
  error: { code: 'VIDEO_GENERATION_FAILED', message: 'video generation failed; use the task ID and error code for troubleshooting',
    stage: 'processing', task_id: jobId, failed_at: recorded.finished_at },
}, null, 2)
const completed = {
  ...recorded, status: 'completed', settlement_status: 'captured', content_url: statusUrl + '/content',
}

// Responses illustrate the wire format. Never put real task data or credentials in a snippet.
const responses = {
  models: { object: 'list', data: [model] },
  generate: accepted,
  jobs: completed,
  list: { object: 'list', data: [completed] },
  download: 'Content-Type: video/mp4\n\n<二进制视频流>',
  cancel: { ...recorded, status: 'canceled', settlement_status: 'released' },
  uploads: { media_id: mediaId, type: 'images', url: '/v1/videos/uploads/' + mediaId + '/content', expires_at: '2027-01-01T08:00:00Z' },
  asset: 'Content-Type: image/jpeg\n\n<二进制图片流>',
}
export function exampleResponse(endpoint: Endpoint) {
  const response = responses[endpoint]
  return typeof response === 'string' ? response : JSON.stringify(response, null, 2)
}

const jobQuery = '?limit=20'
const binaryPath = { download: 'video.mp4', asset: 'asset.jpg' }

export function requestExample(endpoint: Endpoint, lang: Language, origin: string, payload?: CreateVideoRequest) {
  const { method, path } = operations[endpoint]
  const address = origin + path.replace('{job_id}', 'YOUR_JOB_ID').replace('{media_id}', 'YOUR_MEDIA_ID')
    + (endpoint === 'list' ? jobQuery : '')
  const output = endpoint === 'asset' || endpoint === 'download' ? binaryPath[endpoint] : ''
  const upload = endpoint === 'uploads'
  const generate = endpoint === 'generate'
  if (generate && !payload) return ''
  if (lang === 'cURL') {
    const lines = [
      'curl -fsS -X ' + method + ' "' + address + (upload ? '?model=YOUR_MODEL_ID' : '') + '"',
      '  -H "Authorization: Bearer $VIDEO_API_KEY"',
    ]
    if (generate) {
      lines.push(
        '  -H "Content-Type: application/json"',
        '  -H "Prefer: respond-async"',
        '  -H "Idempotency-Key: ${VIDEO_REQUEST_ID:?set VIDEO_REQUEST_ID}"',
        "  --data-binary @- <<'JSON'\n" + JSON.stringify(payload, null, 2) + '\nJSON'
      )
    }
    if (upload) lines.push('  -F "file=@frame.jpg"', '  -F "type=images"')
    if (output) lines.push('  --output ' + output)
    return lines.join(' \\\n')
  }

  const lines = [
    'import os',
    'import requests',
    '',
    'url = ' + JSON.stringify(address),
    'headers = {',
    '    "Authorization": "Bearer " + os.environ["VIDEO_API_KEY"],',
  ]
  if (generate) lines.push(
    '    "Prefer": "respond-async",',
    '    "Idempotency-Key": os.environ["VIDEO_REQUEST_ID"],',
  )
  lines.push('}')
  if (generate) lines.push('body = ' + JSON.stringify(payload, null, 4))
  if (upload) {
    lines.push(
      'with open("frame.jpg", "rb") as file:',
      '    res = requests.post(',
      '        url, headers=headers, timeout=120,',
      '        params={"model": "YOUR_MODEL_ID"},',
      '        files={"file": file}, data={"type": "images"},',
      '    )'
    )
  } else {
    const option = generate ? ', json=body' : output ? ', stream=True' : ''
    lines.push('res = requests.' + method.toLowerCase() + '(url, headers=headers' + option + ', timeout=120)')
  }
  lines.push('res.raise_for_status()')
  if (output) lines.push('with open("' + output + '", "wb") as file:', '    for block in res.iter_content(65536):', '        file.write(block)')
  else lines.push('print(res.json())')
  return lines.join('\n')
}

// Render as text nodes, including all values provided by the model catalogue.
export function codeParts(source: string) {
  return source.split(/("(?:[^"\\]|\\.)*"|\b(?:curl|import|as|for|with|in|print|True)\b|\b\d+\b|-[A-Za-z-]+)/g)
    .map((value, index) => ({
      value,
      kind: !(index % 2) ? '' : value.startsWith('"') ? 'literal' : /^[-\d]/.test(value) ? 'flag' : 'keyword',
    }))
}
