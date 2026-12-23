<template>
  <div class="lab">
    <div class="bar">
      <b>{{ kind === 'html' ? 'HTML 预览' : 'JavaScript 沙箱' }}</b>
      <button @click="copyToClipboard(source)">复制代码</button>
      <button v-if="!busy" class="launch" @click="run">{{ kind==='html'?'刷新预览':'运行' }}</button>
      <button v-else @click="stop">停止</button>
      <button aria-label="关闭代码" @click="$emit('close')"><Icon name="x" size="sm"/></button>
    </div>
    <textarea v-model="source" aria-label="源代码" spellcheck="false" />
    <small>{{ kind==='html' ? '仅预览静态 HTML 与 CSS，禁用脚本和外部资源。' : '在独立虚拟机中执行，支持 console.log，无浏览器和网络接口。' }}</small>
    <iframe v-if="kind==='html'" title="静态预览" sandbox="" referrerpolicy="no-referrer" :srcdoc="page"/>
    <pre v-else>{{ output || '点击运行查看输出' }}</pre>
  </div>
</template>
<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import DOMPurify from 'dompurify'
import Icon from '@/components/icons/Icon.vue'
import { useClipboard } from '@/composables/useClipboard'

const props=defineProps<{code:string;kind:'js'|'html'}>()
defineEmits<{close:[]}>()
const {copyToClipboard}=useClipboard()
const source=ref(props.code)
const output=ref('')
const page=ref('')
const busy=ref(false)
let worker:Worker|undefined
let timer:number|undefined
function stop(){
  window.clearTimeout(timer)
  worker?.terminate()
  worker=undefined
  if (busy.value) output.value='已停止执行'
  busy.value=false
}
function run(){
  if (props.kind==='html') {
    const safe=DOMPurify.sanitize('<div>'+source.value+'</div>',{
      USE_PROFILES:{html:true},
      FORBID_TAGS:['iframe','object','embed','a','form','input','img','video','audio','source','link','meta','base','script'],
      FORBID_ATTR:['src','srcset','href','action','formaction','poster','background','ping']
    })
    page.value=`<!doctype html><meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'">`+safe
    return
  }
  stop()
  busy.value=true
  output.value='正在启动…'
  worker=new Worker(new URL('./runner.worker.ts',import.meta.url),{type:'module'})
  worker.onmessage=({data})=>{stop();output.value=data}
  worker.onerror=()=>{stop();output.value='当前浏览器无法启动沙箱'}
  timer=window.setTimeout(()=>{stop();output.value='执行超时'},8000)
  worker.postMessage(source.value)
}
if(props.kind==='html') run()
onBeforeUnmount(stop)
</script>
<style scoped>
.lab { display:grid; gap:12px; grid-template-rows:auto minmax(110px,1fr) auto minmax(90px,1fr); height:min(72dvh,720px) }
.bar { display:flex; align-items:center; gap:10px; font-size:13px }
.bar b { margin-right:auto }
.bar button { background:var(--tile); padding:7px 10px; border-radius:9px }
.bar .launch { background:var(--cr-primary, #91caf8); color:var(--cr-on-primary, #0a1120) }
textarea,pre,iframe { background:var(--cr-panel, #0a0d14); padding:14px; font:13px/1.7 Consolas,monospace; color:var(--cr-copy, #cef4fb); border:1px solid var(--cr-control-line, #333a4b); border-radius:10px; resize:none; height:100%; width:100%; overflow:auto }
iframe { background:white; padding:0 }
small { color:var(--soft) }
</style>
