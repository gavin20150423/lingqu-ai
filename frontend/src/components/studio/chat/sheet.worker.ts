import {read,utils} from 'xlsx'

self.onmessage=async({data}:{data:File})=>{
  try {
    const bytes=new Uint8Array(await data.arrayBuffer())
    if (data.name.toLowerCase().endsWith('.xlsx')) {
      const {unzipSync}=await import('fflate')
      let size=0
      unzipSync(bytes,{filter:entry=>{
        size+=entry.originalSize
        if(size>30*1024*1024) throw new Error('工作簿解压后超过 30 MB')
        return false
      }})
    }
    const workbook=read(bytes,{type:'array',sheetRows:2001,cellHTML:false,cellFormula:false})
    let text=''
    for(const name of workbook.SheetNames) {
      const sheet=workbook.Sheets[name]
      if(!sheet['!ref']) continue
      const range=utils.decode_range(sheet['!fullref']||sheet['!ref'])
      if (range.e.r>=2000 || range.e.c>=150) throw new Error('单张工作表最多 2000 行、150 列，请缩减范围')
      text+=name+'\n'+utils.sheet_to_csv(sheet,{blankrows:false})+'\n'
      if (text.length>60000) break
    }
    self.postMessage({text})
  } catch(error) {
    self.postMessage({error:error instanceof Error ? error.message : '无法读取表格'})
  }
}
