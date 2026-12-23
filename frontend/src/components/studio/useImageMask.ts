import { computed, ref, shallowRef } from 'vue'

type Point = { x:number; y:number }
type Stroke = { radius:number; points:Point[] }

function toPng(canvas:HTMLCanvasElement) {
  return new Promise<Blob>((resolve,reject)=>canvas.toBlob(blob=>blob?resolve(blob):reject(new Error('PNG')), 'image/png'))
}

export function useImageMask() {
  const references=shallowRef<{url:string;blob:Blob;width:number;height:number;name?:string}[]>([])
  const reference=computed(()=>references.value[0])
  const mask=ref<HTMLCanvasElement>()
  const brush=ref(false)
  const radius=ref(22)
  const strokes=shallowRef<Stroke[]>([])
  let pointer:number | undefined
  let version=0

  function clearMask(){
    strokes.value=[]
    pointer=undefined
    const canvas=mask.value
    if(canvas)canvas.getContext('2d')?.clearRect(0,0,canvas.width,canvas.height)
  }
  function removeReference(index?:number){
    version++
    if(index==null || index===0){ clearMask(); brush.value=false }
    const items=references.value.slice()
    const removed=index==null ? items.splice(0) : items.splice(index,1)
    for(const item of removed)URL.revokeObjectURL(item.url)
    references.value=items
  }
  function makePrimary(index:number){
    if(!index || !references.value[index])return
    const items=references.value.slice()
    clearMask()
    brush.value=false
    items.unshift(...items.splice(index,1))
    references.value=items
  }
  async function loadReference(blob:Blob){
    if(!['image/png','image/jpeg','image/webp'].includes(blob.type) || blob.size>15*1024*1024)throw new Error('file')
    const seq=++version
    const bitmap=await createImageBitmap(blob)
    const canvas=document.createElement('canvas')
    const scale=Math.min(1,2048/Math.max(bitmap.width,bitmap.height))
    canvas.width=Math.max(1,Math.round(bitmap.width*scale))
    canvas.height=Math.max(1,Math.round(bitmap.height*scale))
    canvas.getContext('2d')!.drawImage(bitmap,0,0,canvas.width,canvas.height)
    bitmap.close()
    const png=await toPng(canvas)
    if(seq!==version)return
    references.value=[...references.value,{url:URL.createObjectURL(png),blob:png,width:canvas.width,height:canvas.height,name:blob instanceof File?blob.name:undefined}]
  }
  function draw(context:CanvasRenderingContext2D,stroke:Stroke,start=0) {
    const points=stroke.points
    context.lineCap=context.lineJoin='round'
    context.lineWidth=2*stroke.radius
    context.strokeStyle='#68e8ef'
    context.beginPath()
    context.moveTo(points[start].x,points[start].y)
    for(let i=start;i<points.length;i++)context.lineTo(points[i].x,points[i].y)
    context.stroke()
  }
  function paint(e:PointerEvent){
    const canvas=mask.value
    if(!canvas || pointer!==e.pointerId)return
    const rect=canvas.getBoundingClientRect()
    const stroke=strokes.value[strokes.value.length-1]
    stroke.points.push({x:(e.clientX-rect.left)*canvas.width/rect.width,y:(e.clientY-rect.top)*canvas.height/rect.height})
    draw(canvas.getContext('2d')!,stroke,Math.max(0,stroke.points.length-2))
  }
  function startPaint(e:PointerEvent){
    const canvas=mask.value
    if(!brush.value || !canvas || pointer!==undefined || e.button!==0)return
    canvas.setPointerCapture(e.pointerId)
    pointer=e.pointerId
    strokes.value=[...strokes.value,{radius:radius.value*canvas.width/canvas.getBoundingClientRect().width,points:[]}]
    paint(e)
  }
  function finish(){pointer=undefined}
  function undo(){
    const previous=strokes.value.slice(0,-1)
    clearMask()
    strokes.value=previous
    for(const stroke of previous)draw(mask.value!.getContext('2d')!,stroke)
  }
  async function exportMask(){
    if(!mask.value || !strokes.value.length)return
    const output=document.createElement('canvas')
    output.width=mask.value.width
    output.height=mask.value.height
    const ctx=output.getContext('2d')!
    ctx.fillRect(0,0,output.width,output.height)
    ctx.globalCompositeOperation='destination-out'
    ctx.drawImage(mask.value,0,0)
    return toPng(output)
  }
  return {reference,references,makePrimary,loadReference,removeReference,brush,mask,radius,strokes,startPaint,paint,finish,undo,clearMask,exportMask}
}
