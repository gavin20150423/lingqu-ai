import {newQuickJSWASMModuleFromVariant, newVariant, shouldInterruptAfterDeadline} from 'quickjs-emscripten-core'
import variant from '@jitl/quickjs-wasmfile-release-sync'
import wasmLocation from '@jitl/quickjs-wasmfile-release-sync/wasm?url'

// Never evaluate model output in the page or expose browser or network APIs to the guest.
self.onmessage=async({data}:{data:string})=>{
  try {
    const engine=await newQuickJSWASMModuleFromVariant(newVariant(variant,{wasmLocation}))
    const vm=engine.newContext()
    try {
      vm.runtime.setMemoryLimit(24*1024*1024)
      vm.runtime.setMaxStackSize(512*1024)
      vm.runtime.setInterruptHandler(shouldInterruptAfterDeadline(Date.now()+1500))
      const output:string[]=[]
      const log=vm.newFunction('print',(...args)=>{
        if(output.length<200) output.push(args.map(v=>vm.getString(v).slice(0,1500)).join(' '))
      })
      vm.setProp(vm.global,'print',log)
      log.dispose()
      const result=vm.evalCode(`const console = {log(...args){print(...args.map(a=>typeof a==='object'?JSON.stringify(a):String(a)))}};
console.warn=console.error=console.info=console.log;
`+data)
      if (result.error) {
        const error=vm.dump(result.error)
        result.error.dispose()
        output.push(String(error?.message || error))
      } else {
        if(vm.typeof(result.value)!=='undefined') output.push(String(vm.dump(result.value)))
        result.value.dispose()
      }
      self.postMessage((output.join('\n')||'运行完成，没有输出').slice(0,20000))
    } finally { vm.dispose() }
  } catch(error) { self.postMessage(error instanceof Error ? error.message : '运行失败') }
}
