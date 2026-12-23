// Refresh small, same-origin stills for the pinned gallery sources.
// Run from frontend with Node, Playwright and Chrome. No service credentials needed.
// Run node tools/cache-video-posters.cjs [id...] to add missing posters or
// refresh specific entries after a source update. Normal builds run offline.
const fs=require('node:fs')
const path=require('node:path')
const { chromium }=require('playwright')
const {published,featured}=require('./gallery-catalog.cjs')
const out=path.resolve(__dirname,'../src/assets/video-posters')
const ids=process.argv.slice(2)
const queue=[...published.map(row=>({row,hero:false})),...featured.map(row=>({row,hero:true}))]
  .filter(({row})=>!ids.length||ids.includes(row.id))
async function run() {
  fs.mkdirSync(out,{recursive:true})
  const browser=await chromium.launch({channel:'chrome',args:['--renderer-process-limit=2']})
  try {
    const worker = async () => {
      const page=await browser.newPage()
      // Use an isolated context without loading any application or remote page scripts.
      await page.setContent('<!doctype html><title>Video poster capture</title>')
      while(queue.length){
        const {row,hero}=queue.shift()
        const {id,preview,video,mirror}=row
        if(!/^[a-zA-Z0-9_-][a-zA-Z0-9_.-]*$/.test(id))throw Error(id)
        const target=path.join(out,(hero?'hero-':'')+id+'.webp')
        if(!ids.length && fs.existsSync(target))continue
        const source=hero?video:preview||video
        const backup=!hero && preview && preview!==video?preview.replace(/^https:\/\/raw\.githubusercontent\.com\/([^/]+\/[^/]+)\/([0-9a-f]+)\//,'https://cdn.jsdelivr.net/gh/$1@$2/'):mirror
        let success=false
        for(const url of [source,backup,source]){
          const candidate=new URL(url)
          if(candidate.protocol!=='https:'||!['raw.githubusercontent.com','cdn.jsdelivr.net'].includes(candidate.hostname)) throw Error('Unexpected URL')
          try{
            const poster=await page.evaluate(async ({url,hero})=>{
              const controller=new AbortController()
              const timeout=setTimeout(()=>controller.abort(),50000)
              let objectURL
              try{
                const reply=await fetch(url,{signal:controller.signal,credentials:'omit',referrerPolicy:'no-referrer'})
                if(!reply.ok)throw Error(String(reply.status))
                const blob=await reply.blob()
                objectURL=URL.createObjectURL(blob)
                const video=url.endsWith('.mp4')
                const media=document.createElement(video?'video':'img')
                if(video){
                  await new Promise((resolve,reject)=>{
                    media.onloadedmetadata=()=>{media.currentTime=hero?media.duration*.65:Math.min(1.2,media.duration*.25)}
                    media.onseeked=resolve
                    media.onerror=()=>reject(Error('Decode error'))
                    controller.signal.onabort=()=>reject(Error('Timeout'))
                    media.src=objectURL
                  })
                }else{
                  media.src=objectURL
                  await media.decode()
                }
                const width=media.videoWidth||media.naturalWidth
                const height=media.videoHeight||media.naturalHeight
                const limit=hero?1440:560
                const ratio=Math.min(1,limit/width,limit/height)
                const canvas=document.createElement('canvas')
                canvas.width=Math.round(width*ratio)
                canvas.height=Math.round(height*ratio)
                const ctx=canvas.getContext('2d')
                ctx.imageSmoothingQuality='high'
                ctx.drawImage(media,0,0,canvas.width,canvas.height)
                return {size:blob.size, data:canvas.toDataURL('image/webp',.76).split(',')[1]}
              }finally{
                clearTimeout(timeout)
                if(objectURL)URL.revokeObjectURL(objectURL)
              }
            },{url,hero})
            const buffer=Buffer.from(poster.data,'base64')
            if(buffer.toString('ascii',8,12)!=='WEBP')throw Error('No WebP encoder')
            fs.writeFileSync(target,buffer)
            console.log(path.basename(target),poster.size,buffer.length)
            success=true
            break
          }catch(e){console.warn(id,e.message.split('\n')[0])}
        }
        if(!success){process.exitCode=1;console.error('Missing poster',id)}
      }
      await page.close()
    }
    await Promise.all([worker(),worker()])
  }finally{await browser.close()}
}
run().catch(e=>{console.error(e.message);process.exitCode=1})
