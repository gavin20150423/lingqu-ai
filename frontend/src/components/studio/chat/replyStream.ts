// Show the first text immediately. Coalesce later tokens that arrive within
// one frame so they only trigger one Markdown render and scroll adjustment.
export function createReplyStream(started: number, render: (chunk: string) => void) {
  let pending = ''
  let frame: number | undefined
  let firstTextMs: number | undefined
  function flush() {
    frame = undefined
    if (!pending) return
    render(pending)
    pending = ''
  }
  function append(chunk: string) {
    if (!chunk) return
    pending += chunk
    if (firstTextMs == null) {
      if (!chunk.trim()) return
      firstTextMs = Math.round(performance.now() - started)
      flush()
    } else if (frame == null) {
      frame = requestAnimationFrame(flush)
    }
  }
  function finish() {
    // Also flush on abort or an interrupted stream and in background tabs.
    if (frame != null) cancelAnimationFrame(frame)
    flush()
  }
  return { append, finish, get firstTextMs() { return firstTextMs } }
}
