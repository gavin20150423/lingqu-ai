import { creativeAgents } from './creative'
import { everydayAgents } from './everyday'
import { productivityAgents } from './productivity'
import { technicalAgents } from './technical'
import type { AgentIcon, AgentPreset, Category, SavedAgent } from './types'

export const categoryTheme: Record<Category | '自定义', { icon: AgentIcon; color: string }> = {
  通用助手: {icon:'sparkles',color:'#90b6ff'},
  写作表达: {icon:'edit',color:'#c4a1ff'},
  编程开发: {icon:'terminal',color:'#5ce1ce'},
  视觉创意: {icon:'image',color:'#ff9ac7'},
  职场办公: {icon:'clipboard',color:'#ffbf7c'},
  产品运营: {icon:'trendingUp',color:'#a8df83'},
  数据分析: {icon:'chartBar',color:'#76ceff'},
  学习语言: {icon:'book',color:'#f2d478'},
  自定义: {icon:'user',color:'#a6a5ff'}
}

export type AgentCard = Omit<AgentPreset, 'category'> & { category: Category | '自定义' }
export type Filter = '全部' | '收藏' | AgentCard['category']

// Interleave specialties so the first screen shows the range of the library.
const collections = [everydayAgents, creativeAgents, technicalAgents, productivityAgents]
const all = collections.flat()
const featured = ['general-assistant','write-editor','dev-engineer','design-image','data-analyst','work-slides','study-translate','product-requirements','general-prompt','work-minutes']
export const presets: AgentPreset[] = [
  ...featured.map(id=>all.find(item=>item.id===id)!),
  ...all.filter(item=>!featured.includes(item.id))
]

export function customCard(agent: SavedAgent): AgentCard {
  return {
    ...agent, id:'custom:'+agent.name, category:'自定义', icon:'user',
    summary:agent.prompt.replace(/\s+/g,' ').slice(0,65), example:'', keywords:''
  }
}

export function findAgents(cards: AgentCard[], filter: Filter, query: string, favorites: string[]) {
  const terms = query.trim().toLowerCase().split(/\s+/).filter(Boolean)
  return cards.filter(card => {
    if(filter==='收藏' ? !favorites.includes(card.id) : filter!=='全部' && filter!==card.category)return false
    if(!terms.length)return true
    const text=[card.name,card.category,card.summary,card.keywords,card.example,card.prompt].join(' ').toLowerCase()
    return terms.every(term=>text.includes(term))
  }).sort((a,b)=> {
    const score=(card:AgentCard)=>terms.filter(term=>card.name.toLowerCase().includes(term)).length
    return score(b)-score(a)
  })
}

export function nameError(name: string, cards: AgentCard[], editingId?: string) {
  const clean=name.trim().toLowerCase()
  if(!clean)return '请输入智能体名称'
  if(clean.length>24)return '名称最多 24 个字符'
  if(cards.some(card=>card.id!==editingId && card.name.trim().toLowerCase()===clean))return '名称已存在，请换一个名称'
  return ''
}
