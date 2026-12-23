// These are editable, localized instructions for our gateway. They are not
// the upstream graph's original prompts, which remain in the linked JSON.
export type RemixSlot = {kind:'start'|'end'|'image'|'audio'|'video'; label:string; optional?:boolean}
export type RemixRecipe = {
  mode:'t2v'|'i2v'|'flf'|'audio'|'v2v'|'reference'
  prompt:string
  original?:string
  slots:RemixSlot[]
}
export interface PublishedExample {
  id:string
  title:string
  author:string
  original:string
  category:string
  model:string
  outputInfo:{width:number;height:number;seconds:number}
  video:string
  preview:string
  mirror:string
  videoPage:string
  inputs:{name:string;url:string}[]
  json:string
  sourcePage:string
  repoName:string
  sourceKind:'comfy'|'examples'|'thinni'
  mediaType:'video'|'animation'
  remix:RemixRecipe
}

export interface ComfyEntry extends Pick<PublishedExample,'id'|'title'|'author'|'original'|'category'|'model'|'outputInfo'|'remix'> {
  output:string
  inputs:string[]
}

export function textShot(prompt:string):RemixRecipe {
  return {mode:'t2v',prompt,slots:[]}
}
export function imageShot(label:string,prompt:string):RemixRecipe {
  return {mode:'i2v',prompt,slots:[{kind:'start',label}]}
}
export function frameShot(first:string,last:string,prompt:string):RemixRecipe {
  return {mode:'flf',prompt,slots:[{kind:'start',label:first},{kind:'end',label:last}]}
}
export function guidedShot(labels:string[],prompt:string):RemixRecipe {
  return {mode:'reference',prompt,slots:labels.map(label=>({kind:'image',label}))}
}
export function pairedShot(kind:'video'|'audio',image:string,media:string,prompt:string):RemixRecipe {
  return {mode:kind==='audio'?'audio':'v2v',prompt,slots:[{kind:'image',label:image},{kind,label:media}]}
}
