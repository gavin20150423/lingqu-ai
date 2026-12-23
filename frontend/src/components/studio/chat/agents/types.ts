import type Icon from '@/components/icons/Icon.vue'

export type AgentIcon = InstanceType<typeof Icon>['$props']['name']
export const categories = [
  '通用助手', '写作表达', '编程开发', '视觉创意', '职场办公', '产品运营', '数据分析', '学习语言'
] as const
export type Category = typeof categories[number]
export type SavedAgent = { name: string; prompt: string }

export type AgentPreset = SavedAgent & {
  id: string
  category: Category
  icon: AgentIcon
  summary: string
  example: string
  keywords: string
}
