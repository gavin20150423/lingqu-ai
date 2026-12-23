<template>
  <section class="next-steps" aria-label="服务查询">
    <RouterLink v-for="item in links" :key="item.path" :to="item.path">
      <span class="step-icon"><Icon :name="item.icon" size="md" /></span>
      <span>
        <strong>{{ item.title }}</strong>
        <small>{{ item.description }}</small>
      </span>
      <Icon name="arrowRight" size="sm" />
    </RouterLink>
  </section>
</template>

<script setup lang="ts">
import Icon from '@/components/icons/Icon.vue'

const links = [
  { path: '/available-channels', icon: 'server', title: '查看可用渠道', description: '确认你的账户可以使用哪些模型和分组。' },
  { path: '/usage', icon: 'chartBar', title: '查看使用记录', description: '按时间和模型查找自己的调用记录。' },
] as const
</script>

<style scoped>
.next-steps { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(320px, 100%), 1fr)); gap: 16px; margin-top: 16px; }
a {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: clamp(16px, 1.6vw, 24px);
  border: 1px solid var(--ui-line-light,#283143);
  border-radius: 16px;
  background: var(--ui-surface,#121721);
  color: var(--ui-link,#adcaff);
}
a:hover { border-color: var(--ui-stroke,#465c86); background: var(--ui-hover,#171f2d); }
a > svg { margin-left: auto; flex: none; }
.step-icon {
  display: grid;
  place-items: center;
  width: 40px;
  height: 40px;
  flex: none;
  border-radius: 12px;
  background: var(--ui-selection,#1c2c47);
}
a + a .step-icon { background: var(--ui-good-tint,#143239); color: var(--cyan); }
strong { color: var(--fg); font-size: 15px; font-weight: 600; }
small { display: block; color: var(--soft); font-size: 13px; margin-top: 4px; }
</style>
