/** Capture the full label without @. Match numbered labels as a whole (1 ≠ 10). */
export const mentionPattern = /[@＠]((?:缺失)?(?:图片\d+|视频\d+|音频\d+|首帧|尾帧))/gu

// Earlier @ labels refer to inputs from a different generation. Never bind
// them to the new output, even if the same slot number happens to exist.
export function remixPrompt(prompt:string, label:string) {
  const text=prompt.replace(mentionPattern,(_token,name:string)=>name.replace(/^缺失/,'')).trim()
  return '@'+label+' '+(text || '参考素材的主体、构图与风格，创作同款。')
}

// History deliberately contains no request body. Keep a small in-memory set of
// user-entered descriptions only, so an output saved this visit can be remixed.
const submitted = new Map<string,string>()
export function rememberPrompt(owner:number, job:string, prompt:string) {
  if (!owner || !job || !prompt || /(?:https?:|blob:|data:|media-library:|Bearer\s|\bsk-)/i.test(prompt)) return
  const key=owner+':'+job
  submitted.set(key,prompt)
  if (submitted.size>24) submitted.delete(submitted.keys().next().value!)
}
export function submittedPrompt(owner:number|undefined, job:string) {
  return owner ? submitted.get(owner+':'+job) : undefined
}

// Media references are loaded without native browser prompts; consume the
// one-time in-app intent token when present so it cannot be replayed.
export function consumeMediaIntent(id:string, _referenceOnly=false) {
  if (!id) return true
  const state=window.history.state
  if (state?.mediaIntent === id) {
    const copy = { ...state }
    delete copy.mediaIntent
    window.history.replaceState(copy,'')
  }
  return true
}

export function missingMentions(text:string, labels:string[]): string[] {
  const available = new Set(labels)
  const missing = new Set<string>()
  for (const [, label] of text.matchAll(new RegExp(mentionPattern))) {
    if (label.startsWith('缺失') || !available.has(label)) missing.add(label)
  }
  return [...missing]
}
