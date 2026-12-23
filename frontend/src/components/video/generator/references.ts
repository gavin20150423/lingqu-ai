import { mentionPattern } from './referenceText'
import type { Assets, MediaSlot } from './media'
import type { VideoOption } from './catalog'

export type ReferenceMode = 'references' | 'frames' | 'text'
export type SlotLimits = Record<MediaSlot,number>
export function limitsFor(model: VideoOption | undefined, mode: ReferenceMode): SlotLimits {
  const refs = model?.maxReferences ?? {image:9,video:3,audio:3}
  const frames = mode === 'frames'
  const extras = mode === 'references' || (frames && model?.capabilitySource === 'aistartlab')
  return {
    start:Number(frames && model?.supportsStartFrame !== false),
    end:Number(frames && model?.supportsEndFrame !== false),
    image:mode === 'references' ? refs.image : 0,
    video:extras ? refs.video : 0, audio:extras ? refs.audio : 0,
  }
}
export function labelFor(slot:MediaSlot,index:number) {
  if (slot==='start') return '首帧'
  if (slot==='end') return '尾帧'
  return ({image:'图片',video:'视频',audio:'音频'})[slot]+(index+1)
}
export const assetReferences = (assets:Assets) =>
  (Object.keys(assets) as MediaSlot[]).flatMap(kind=>assets[kind].map((asset,index)=>({
    kind, index, asset, label:labelFor(kind,index), name:asset.name, url:asset.url,
  })))

export function rewriteReferences(text:string, replacements:Map<string,string>) {
  return text.replace(mentionPattern, (token,label:string)=> replacements.has(label) ? '@'+replacements.get(label) : token)
}

// Derive the new label from the asset, never from its old position. Replacing
// in a single pass also works when two assets exchange positions.
export function retarget(text:string, before:ReturnType<typeof assetReferences>, after:ReturnType<typeof assetReferences>) {
  const next = new Map(after.map(row=>[row.asset,row.label]))
  return rewriteReferences(text,new Map(before.map(row=>[row.label,next.get(row.asset) ?? '缺失'+row.label])))
}
