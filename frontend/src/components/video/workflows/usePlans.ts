import { computed, ref, watch } from 'vue'
import { cleanPlan, covers, frame, uid, type Plan } from './plan'
import { exampleById } from './published'

export type Cue = {title:string;category:string;cover:string;cue:string;tip:string;sourceId?:string}
export const cueCategories = ['运镜','光影','转场','叙事']
export function validCue(item:Cue) {
  return !!item && typeof item.title==='string' && item.title.trim().length>0 && item.title.length<=32 &&
    typeof item.cue==='string' && item.cue.trim().length>0 && item.cue.length<=12000 &&
    typeof item.tip==='string' && item.tip.length<=180 && cueCategories.includes(item.category) &&
    typeof item.cover==='string' && Object.prototype.hasOwnProperty.call(covers,item.cover)
}

interface Saved {
  id:string
  data:Plan
}
function readSaved(raw:unknown):Saved[] {
  if (!Array.isArray(raw)) return []
  return raw.slice(0,40).map(row=>{
    if(typeof row?.id!=='string') throw Error('invalid')
    return {id:row.id, data:cleanPlan(row.data,true)}
  })
}
export function usePlans(owner:number){
  const key='lingqu:film-plans:1:'+owner
  const plan=ref<Plan>({name:'未命名工作流',subject:'',style:'',ratio:'16:9',requirements:'',shots:[frame()]})
  const saved=ref<Saved[]>([])
  const likes=ref<string[]>([])
  const warning=ref('')
  const status=ref('')
  const active=ref<string>()
  const selected=ref('start')
  const shot=computed(()=>plan.value.shots.find(s=>s.id===selected.value))
  const own=computed(()=>saved.value.find(item=>item.id===active.value))
  const dirty=ref(false)
  const custom=ref<Cue[]>([])
  const cues=custom
  try {
    const data=JSON.parse(localStorage.getItem(key)||'null')
    if(data){
      likes.value=Array.isArray(data.likes)?data.likes.filter((s:unknown)=>typeof s==='string'):[]
      saved.value=readSaved(data.saved)
      plan.value=cleanPlan(data.plan,true)
      active.value=typeof data.active==='string'?data.active:undefined
      dirty.value=!!data.dirty
      if(Array.isArray(data.custom))custom.value=data.custom.filter(validCue).slice(0,100)
      if(Number.isInteger(data.cursor))selected.value=plan.value.shots[data.cursor]?.id||'start'
      else if(data.cursor==='end')selected.value='end'
    }
  }catch{warning.value='读取本机工作流失败，请使用 JSON 备份恢复。'}
  function persist(){
    try {
      const cursor=selected.value==='end'?'end':plan.value.shots.findIndex(item=>item.id===selected.value)
      localStorage.setItem(key,JSON.stringify({plan:plan.value,active:active.value,dirty:dirty.value,saved:saved.value,likes:likes.value,custom:custom.value,cursor}))
      warning.value=''
      return true
    }catch{
      warning.value='浏览器可用空间不足，最新改动未写入本机，请导出 JSON。'
      return false
    }
  }
  // Keep the storage key bound to the owner at mount, even during sign-out.
  watch(plan,()=>{dirty.value=true;status.value=''},{deep:true,flush:'sync'})
  watch([plan,likes,active,saved,dirty,selected,custom],persist,{deep:true})
  function replace(next:Plan,id?:string,asDraft=false){
    if(dirty.value && !window.confirm('打开后将替换当前草稿。需要保留时，请先另存为模板。继续吗？'))return false
    plan.value=cleanPlan(next,true)
    selected.value='start'
    active.value=id
    dirty.value=asDraft
    status.value=''
    return true
  }
  function save(copy=false) {
    if(!plan.value.name.trim())throw Error('请为这个工作流命名。')
    if((copy||!own.value)&&saved.value.length>=40)throw Error('本机最多保存 40 个模板，请先导出并整理旧模板。')
    const id=copy||!own.value?uid():own.value.id
    const data=cleanPlan(plan.value,true)
    if(copy&&own.value) data.name=data.name.slice(0,60)+' 副本'
    plan.value.name=data.name
    active.value=id
    saved.value=[{id,data},...saved.value.filter(row=>row.id!==id)]
    dirty.value=false
    status.value=persist()?'已保存至我的工作流':''
  }
  function remove(item:Saved){
    if(!confirm('从本机删除「'+item.data.name+'」？'))return
    saved.value=saved.value.filter(row=>row.id!==item.id)
    if(active.value===item.id){active.value=undefined;dirty.value=true}
  }
  function favorite(id:string){
    likes.value=likes.value.includes(id)?likes.value.filter(item=>item!==id):[...likes.value,id]
  }
  function saveCue(item:Cue,previous?:string){
    const {category,cover}=item
    const data={category,cover,title:item.title.trim(),cue:item.cue.trim(),tip:item.tip.trim(),sourceId:exampleById(item.sourceId)?.id}
    if(!validCue(data))throw Error('请填写技巧名称和提示词，提示词不能超过 12,000 字。')
    if(!previous&&custom.value.length>=100)throw Error('已保存 100 条技巧，请先整理旧技巧。')
    if(cues.value.some(row=>row.title===data.title&&row.title!==previous)||exampleById(data.title))throw Error('已存在同名技巧，请修改名称。')
    const old=custom.value
    const liked=likes.value
    custom.value=[data,...old.filter(row=>row.title!==previous)]
    if(previous)likes.value=liked.map(key=>key===previous?data.title:key)
    if(!persist()){
      custom.value=old
      likes.value=liked
      throw Error('本机可用空间不足，未保存技巧。')
    }
  }
  function removeCue(title:string){
    if(!custom.value.some(row=>row.title===title)||!confirm('删除「'+title+'」？已添加到分镜的内容会保留。'))return
    custom.value=custom.value.filter(row=>row.title!==title)
    likes.value=likes.value.filter(key=>key!==title)
  }
  return {plan,saved,likes,warning,status,selected,shot,own,dirty,replace,save,remove,favorite,cues,custom,saveCue,removeCue}
}
