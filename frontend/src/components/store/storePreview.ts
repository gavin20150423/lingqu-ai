import type { StoreCategory, StoreOrder, StoreProduct } from '@/types/store'

// Loaded only by the local studio preview. Nothing is persisted across page mounts.
export function createStorePreview() {
  const categories: StoreCategory[] = ['会员卡', '创作额度', '素材包', '负载额度'].map((name, index) => ({
    id: -(index + 1), name, enabled: true, sort_order: index,
  }))
  const editions = [
    {
      category: 0, print: '30 天', name: '创作会员 · 月卡', price: 39, original: 49, stock: 128,
      description: '解锁高清导出和会员专属模板。兑换后连续 30 天有效。',
    },
    {
      category: 1, print: '100 张', name: '高清生图包', price: 19.9, original: 25, stock: 64,
      description: '适合商品图、插画和海报创作，每次生成一张高清图。',
    },
    {
      category: 1, print: '20 次', name: '视频生成体验卡', price: 29.9, original: 39, stock: 12,
      description: '支持文生视频和图生视频，每次可生成 5 秒短片。',
    },
    {
      category: 2, print: '48 款', name: '电影感调色预设', price: 12, stock: 80,
      description: '收录胶片、日落和霓虹夜景等风格，凭兑换码领取整套预设。',
    },
    {
      category: 3, print: '500 点', name: '负载额度补充包', price: 9.9, stock: 0, credits: 500,
      description: '为高负载时段补充 500 点额度，按购买数量累加。',
    },
    {
      category: 0, print: '90 天', name: '创作会员 · 季卡', price: 99, original: 147, stock: 36,
      description: '含 90 天会员权益，支持批量创作、高清导出及专属模板。',
    },
    {
      category: 2, print: '150 组', name: '商业摄影提示词集', price: 16.8, stock: 47,
      description: '涵盖布光、构图与镜头语言，凭兑换码获取可编辑的提示词。',
    },
    {
      category: 1, print: '1,000 张', name: '批量生图工作室包', price: 159, original: 199, stock: 0,
      description: '为团队批量制作商品图与广告素材，兑换后可分次使用。',
    },
  ]
  const products: StoreProduct[] = editions.map((entry, index) => ({
    id: -(index + 1), category_id: categories[entry.category].id,
    name: entry.name, description: entry.description, price: entry.price,
    original_price: entry.original, stock: entry.stock, stock_unlimited: !!entry.credits,
    enabled: true, sort_order: index, min_purchase: 1, max_purchase: 5, auto_delivery: true,
    product_type: entry.credits ? 'load_factor_credits' : 'card_key',
    load_factor_credits_per_unit: entry.credits ?? 0, balance_only: false,
    allow_platform_payment: false, allow_balance_payment: false, allow_points_payment: false,
  }))

  let sequence = 0
  function makeOrder(product: StoreProduct, quantity: number, date = new Date()): StoreOrder {
    const number = String(++sequence).padStart(4, '0')
    const credits = product.load_factor_credits_per_unit * quantity
    return {
      id: -sequence, order_no: 'DEMO-' + number, user_id: -1,
      product_id: product.id, product_name: product.name, product_type: product.product_type,
      status: 'completed', unit_price: product.price, quantity,
      total_amount: Math.round(product.price * quantity * 100) / 100, points_amount: 0,
      payment_method: 'demo', created_at: date.toISOString(), load_factor_credits_awarded: credits,
      delivered_files: [],
      delivered_cards: credits ? [] : Array.from({ length: quantity }, (_, i) => 'DEMO-' + number + '-VOID-0' + (i + 1)),
    }
  }
  const orders = [
    makeOrder(products[4], 1, new Date(Date.now() - 2 * 86400000)),
    makeOrder(products[1], 1, new Date(Date.now() - 3600000)),
  ].reverse()

  return {
    categories, products, orders,
    badge: '本地演示 · 不扣款',
    notice: '模拟结算，不会扣款或发放真实权益。刷新页面后重置。',
    historyHint: '仅展示本次预览的模拟订单。演示兑换码无效，刷新页面后重置。',
    buy: '模拟购买',
    success: '模拟购买完成',
    delivered: '未发生真实扣款，演示兑换码和额度仅用于预览。',
    caption: (id: number) => editions[-id - 1]?.print,
    purchase(product: StoreProduct, quantity: number) {
      if (!product.stock_unlimited) product.stock -= quantity
      return makeOrder(product, quantity)
    },
  }
}
