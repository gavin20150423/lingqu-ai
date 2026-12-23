import { maxPrompt, maxShots, maxWorkflowSeconds, workflowShots, workflowRatios, type WorkflowShot } from '../storyboard'
import type { MapNode } from './nodeLayout'
import {exampleById} from './published'

export const ratios=workflowRatios
export const covers:Record<string,string>={source:'待选素材',orbit:'星环',boot:'涉水',compass:'指南针',visor:'面罩',beacon:'光柱',rain:'雨夜',forest:'小狐狸',perfume:'香水',sail:'海岛',sun:'超跑',bloom:'琉璃',spire:'冰湖',tide:'星海',crane:'纸鹤'}
export const motions={zoomIn:'缓慢推进',zoomOut:'缓慢拉远',fade:'淡入淡出',none:'静止画面'}
export interface Frame {
  id:string
  cover:string
  art?:string
  requirements?:string
  sourceId?:string
  text:string
  seconds:number
  caption:string
  motion:keyof typeof motions
}
export interface Plan {
  name:string
  subject:string
  style:string
  ratio:string
  requirements:string
  shots:Frame[]
}
export type Row = WorkflowShot
export type Handoff = { title:string;prompt:string;seconds:number;ratio:string;requirements:string;cover:string;sourceId?:string }
export const uid=()=>crypto.randomUUID()
export const coverURL=(id:string)=>id==='source'?'':'/brand/'+(['sun','bloom','spire','tide','crane'].includes(id)?'home/':'film/')+(Object.prototype.hasOwnProperty.call(covers,id)?id:'orbit')+'.webp'
export const secondsOf=(shots:{seconds:number}[])=>shots.reduce((n,s)=>n+s.seconds,0)
export function frame(text='',cover='source',seconds=4,caption='',motion:Frame['motion']='zoomIn'):Frame{
  return {id:uid(),text,cover,seconds,caption,motion}
}
export function fromRows(rows:Row[], name:string, ratio='16:9', cover='source'):Plan {
  const shots=workflowShots(rows).map((row,i)=>({
    ...frame(row.text,cover,row.seconds,row.caption||'',i%2?'zoomOut':'zoomIn'),requirements:row.requirements,sourceId:exampleById(row.sourceId)?.id
  }))
  return {name,subject:'',style:'',requirements:'',ratio,shots}
}
export function prompts(plan:Plan){
  return workflowShots(plan.shots.map(shot=>{
    if (shot.text.includes('{主体}') && !plan.subject.trim()) throw Error('请先在全局设置中填写主体。')
    if (!shot.text.trim()) throw Error('请补充空白镜头的画面描述。')
    const description=shot.text.replace(/\{主体\}/g,()=>plan.subject.trim()).trim()
    const text=[description,plan.style.trim()].filter(Boolean).join('\n')
    return {text,seconds:shot.seconds}
  }))
}
function read(value:unknown,limit:number){
  if(typeof value!=='string'||value.length>limit)throw Error('工作流文本格式或长度不正确。')
  return value
}
export function cleanPlan(value:unknown,local=false):Plan {
  if(!value || typeof value!=='object')throw Error('请选择有效的工作流。')
  const input=value as Plan
  if(!ratios.includes(input.ratio)|| !Array.isArray(input.shots)|| input.shots.length<1 || input.shots.length>maxShots)throw Error('请检查画幅或镜头数量，单个工作流支持 1 至 50 个镜头。')
  const name=read(input.name,64)
  const shots=input.shots.map(row=>{
    if(!row||typeof row.cover!=='string'||typeof row.motion!=='string'||
      !Object.prototype.hasOwnProperty.call(covers,row.cover)||!Object.prototype.hasOwnProperty.call(motions,row.motion)||
      !Number.isInteger(row.seconds)||row.seconds<1||row.seconds>maxWorkflowSeconds)throw Error('请检查配图、效果或镜头时长，支持 1 至 30 秒。')
    const result=frame(read(row.text,maxPrompt),row.cover,row.seconds,read(row.caption,180),row.motion)
    if(row.requirements)result.requirements=read(row.requirements,500)
    if(row.sourceId)result.sourceId=exampleById(row.sourceId)?.id
    if(local && row.art)result.art=read(row.art,160)
    return result
  })
  return {name,subject:read(input.subject,300),style:read(input.style,500),ratio:input.ratio,requirements:read(input.requirements||'',500),shots}
}
export const format='lingqu.video.v1'
export function share(plan:Plan) {
  const out=cleanPlan(plan)
  return JSON.stringify({format,plan:out},null,2)
}
export function graph(plan:Plan,url:(shot:Frame)=>string):MapNode[]{
  return [
    {id:'start',inputs:[],kind:'start',title:plan.subject||plan.name||'全局设置',label:'01  /  全局设置',detail:plan.ratio+' · '+(plan.style||'主体与风格')},
    ...plan.shots.map((shot,i)=>({
      id:shot.id,kind:'shot' as const,inputs:['start'],title:shot.caption||shot.text||'编辑镜头',image:url(shot),
      label:'镜头 '+String(i+1).padStart(2,'0')+'   ·   '+shot.seconds+'s',detail:motions[shot.motion]
    })),
    {id:'end',kind:'end',inputs:plan.shots.map(s=>s.id),title:plan.shots.length+' 镜 · '+secondsOf(plan.shots)+' 秒',label:'03  /  输出',detail:'分镜表 · 生成 · 剪辑'}
  ]
}
