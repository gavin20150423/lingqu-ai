import type { Attachment } from './library'

export const accept = '.pdf,.docx,.xls,.xlsx,.md,.txt,.csv,.json,.js,.ts,.py,.html,.css,.xml,.log,.png,.jpg,.jpeg,.webp'
const maxChars=60000
async function word(file:File) {
  const {unzipSync,strFromU8}=await import('fflate')
  const bytes=new Uint8Array(await file.arrayBuffer())
  const data=unzipSync(bytes,{filter:entry=>entry.name==='word/document.xml' && entry.originalSize<8*1024*1024})
  if (!data['word/document.xml']) throw new Error('Word 内容过大或格式异常')
  const xml=new DOMParser().parseFromString(strFromU8(data['word/document.xml']),'application/xml')
  if (xml.querySelector('parsererror')) throw new Error('Word 文档解析失败')
  return Array.from(xml.getElementsByTagNameNS('*','p'),p=>p.textContent).join('\n')
}

async function pdf(file:File) {
  const pdfjs=await import('pdfjs-dist')
  pdfjs.GlobalWorkerOptions.workerSrc=(await import('pdfjs-dist/build/pdf.worker.min.mjs?url')).default
  const task=pdfjs.getDocument({data:await file.arrayBuffer(),useWasm:false})
  try {
    const document=await task.promise
    if (document.numPages>100) throw new Error('请将 PDF 拆分为 100 页以内')
    let text=''
    for(let n=1;n<=document.numPages;n++) {
      const page=await document.getPage(n)
      const items=(await page.getTextContent()).items
      const content=items.map(i=>'str' in i ? i.str : '').join(' ').trim()
      if (content) text+='\n第 '+n+' 页\n'+content
      page.cleanup()
      if (text.length>maxChars) break
    }
    return text
  } finally { await task.destroy() }
}

async function image(file:File) {
  const bitmap=await createImageBitmap(file)
  try {
    const ratio=Math.min(1,1560/Math.max(bitmap.width,bitmap.height))
    const canvas=document.createElement('canvas')
    canvas.width=Math.max(1,Math.round(bitmap.width*ratio))
    canvas.height=Math.max(1,Math.round(bitmap.height*ratio))
    const ctx=canvas.getContext('2d')
    if (!ctx) throw new Error('此浏览器无法读取图片')
    ctx.fillStyle='#fff'
    ctx.fillRect(0,0,canvas.width,canvas.height)
    ctx.drawImage(bitmap,0,0,canvas.width,canvas.height)
    return canvas.toDataURL('image/jpeg',0.82)
  } finally { bitmap.close() }
}

async function sheet(file:File) {
  const worker = new Worker(new URL('./sheet.worker.ts',import.meta.url),{type:'module'})
  try {
    return await new Promise<string>((resolve,reject)=>{
      const timeout=setTimeout(()=>reject(new Error('表格解析超时，请精简后重试')),9000)
      worker.onerror=()=>{clearTimeout(timeout);reject(new Error('无法打开此表格'))}
      worker.onmessage=({data})=>{
        clearTimeout(timeout)
        if(data.error) reject(new Error(data.error))
        else resolve(data.text)
      }
      worker.postMessage(file)
    })
  } finally { worker.terminate() }
}

export async function readAttachment(file:File,library=false):Promise<Attachment> {
  const name=file.name
  const ext='.'+name.split('.').pop()?.toLowerCase()
  if (!accept.split(',').includes(ext)) throw new Error('请使用 PDF、DOCX、Excel、文本或图片')
  if (file.size>10*1024*1024) throw new Error('单个文件不能超过 10 MB')
  if (/^\.(png|jpg|jpeg|webp)$/.test(ext)) {
    if (library) throw new Error('图片请直接添加到消息，知识库仅支持文档')
    return {name,image:await image(file)}
  }
  const text=(await (ext==='.pdf'?pdf(file):ext==='.docx'?word(file):/^\.xlsx?$/.test(ext)?sheet(file):file.text())).trim()
  if (!text) throw new Error('未提取到文字，扫描件请作为图片上传')
  if(text.length>maxChars) throw new Error('内容超过 6 万字符，请拆分后重试')
  return {name,text}
}
