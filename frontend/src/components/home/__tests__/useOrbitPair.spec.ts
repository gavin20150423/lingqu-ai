import { describe, expect, it } from 'vitest'
import { pickSources } from '../useOrbitPair'

function source(model: number, x: number, opacity = 1) {
  return { node: document.createElement('button'), model, x, y: 300, size: 44, opacity }
}

describe('model flights', () => {
  it('starts from the visible copy of a model on the same side', () => {
    const left = source(0, 310)
    const right = source(2, 945)
    const nodes = [source(0, 776), source(2, 205), source(0, 90, .2), left, right]
    expect(pickSources(nodes, 600, [0, 2], [])).toEqual([left, right])
  })

  it('prefers new visible models if a drag hides the requested models', () => {
    const nodes = [source(0, 80), source(1, 320, .85), source(2, 980, 0), source(1, 900), source(3, 1020)]
    const picked = pickSources(nodes, 600, [4, 2], [0, 5])
    expect(picked.map(s => s?.model)).toEqual([1, 3])
  })

  it('does not use a hidden source or reuse a model on both sides', () => {
    const nodes = [source(4, 240), source(4, 940), source(2, 870, .12)]
    expect(pickSources(nodes, 600, [4, 2], [])).toEqual([nodes[0], undefined])
  })
})
