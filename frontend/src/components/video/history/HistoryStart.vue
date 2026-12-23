<template>
  <section class="start" aria-label="开始创作">
    <div class="welcome">
      <div class="sky" aria-hidden="true"><PublishedFilm :item="banner" :active="false" hero /></div>
      <div class="welcome-copy">
        <span class="eyebrow"><Icon name="clock" size="sm" /> 生成记录</span>
        <h1>还没有视频任务</h1>
        <p>在网页或通过 API 提交视频后，可以在这里跟踪进度、下载成片或继续剪辑。成片保留24小时，请尽快保存到素材库。</p>
        <div class="actions">
          <RouterLink v-if="noGroup" class="primary" to="/videos?tab=story"><Icon name="clipboard" size="sm" />编写分镜</RouterLink>
          <RouterLink v-else class="primary" to="/videos?tab=generate"><Icon name="plus" size="sm" />创建视频</RouterLink>
          <RouterLink to="/videos?tab=edit"><Icon name="edit" size="sm" />剪辑本地素材</RouterLink>
        </div>
        <p v-if="noGroup" class="access">当前账号还未开通视频生成，可以先做分镜或剪辑。<RouterLink to="/conversations">联系支持 <Icon name="arrowRight" size="xs" /></RouterLink></p>
      </div>
      <RouterLink class="credit" :to="{path:'/videos', query:{remix:banner.id}}">
        封面 · {{ banner.title }} <Icon name="arrowRight" size="xs" />
      </RouterLink>
    </div>

    <header>
      <h2>从灵感开始</h2>
      <RouterLink to="/videos">全部灵感 <Icon name="arrowRight" size="sm" /></RouterLink>
    </header>
    <div class="samples">
      <RouterLink v-for="item in picks" :key="item.id" :to="{path:'/videos', query:{remix:item.id}}"
        :aria-label="'做同款 '+item.title" @mouseenter="hover=item.id" @mouseleave="hover=''">
        <div class="poster">
          <PublishedFilm :item="item" :active="true" :hover="hover===item.id" />
          <span>{{ item.category }}</span>
          <time>{{ item.outputInfo.seconds.toFixed(1) }} 秒</time>
        </div>
        <div class="caption">
          <strong>{{ item.title }}</strong><span><Icon name="sparkles" size="xs" />做同款</span>
        </div>
      </RouterLink>
    </div>
  </section>
</template>
<script setup lang="ts">
import { ref, onMounted } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { userGroupsAPI } from '@/api/groups'
import PublishedFilm from '../workflows/PublishedFilm.vue'
import { published, exampleById, type PublishedExample } from '../workflows/published'

const banner = published[2]
const picks = ['video_minimax_h3_t2v', 'templates_product_scene_transformation', 'api_seedance2_5_i2v_1080p', 'api_pixverse_v7_t2v', 'video_ltx2_5_flf2v']
  .map(exampleById).filter((item):item is PublishedExample => !!item)
const hover = ref('')
const noGroup = ref(false)
onMounted(async () => {
  try {
    const groups = await userGroupsAPI.getAvailable()
    noGroup.value = !groups.some(group => group.status === 'active' && group.platform === 'xiaoapi')
  } catch { /* History remains usable without the optional permission hint. */ }
})
</script>
<style scoped>
.welcome{position:relative;isolation:isolate;display:flex;align-items:center;min-height:clamp(294px,23vw,390px);background:var(--cr-panel-soft, #101927);border:1px solid var(--cr-line, #2c394d);border-radius:18px;overflow:hidden}
.sky,.sky:after{position:absolute;inset:0;z-index:-1}
.sky{left:34%}
.sky :deep(img){object-position:center 10%}
.sky:after{content:'';z-index:1;background:linear-gradient(90deg,var(--cr-panel, #101927),var(--cr-glass, rgba(16,25,39,.85)) 12%,transparent 68%),linear-gradient(0deg,var(--cr-dots, #0c142766),transparent 45%)}
.welcome-copy{padding:clamp(26px,3.4vw,68px);width:min(615px,65%)}
.eyebrow,header,.actions,a,.caption,.caption span{display:flex;align-items:center;gap:7px}
.eyebrow{font-size:13px;color:var(--cr-blue, #a8ceff)}
h1{font-size:clamp(26px,2.25vw,40px);margin:12px 0 7px;font-weight:650;letter-spacing:-.035em;color:var(--cr-ink, #f1f5ff)}
p{color:var(--cr-copy, #bdcbe1);line-height:1.8;font-size:14px;text-wrap:pretty}
.actions{gap:10px;margin-top:22px}
.actions a{padding:10px 17px;border:1px solid var(--cr-line, #50627c);border-radius:9px;background:var(--cr-inset, #192539b3);color:var(--cr-ink, #e7efff);font-weight:550;transition:.18s}
.actions .primary{background:linear-gradient(110deg,var(--cr-primary, #addfff),var(--cr-primary-end, #bdbaff));border-color:transparent;color:var(--cr-on-primary, #0a1b33)}
.actions a:hover,.credit:hover{filter:brightness(1.13)}
.access{margin-top:18px;color:var(--cr-muted, #9dacc7);font-size:12px}
.access a{display:inline-flex;color:var(--cr-blue, #bad7ff);gap:3px}
.credit{position:absolute;right:18px;bottom:16px;color:#e3ecfa;font-size:12px;background:#0c122260;padding:6px 10px;border-radius:8px;backdrop-filter:blur(12px)}
header{justify-content:space-between;margin:32px 0 15px}
h2{font-size:18px;font-weight:600}
header a{color:var(--cr-copy, #a9bddf)}
header a:hover,.access a:hover{color:var(--cr-blue, white)}
.samples{display:grid;gap:clamp(12px,1.1vw,22px);grid-template-columns:repeat(5,minmax(0,1fr))}
.samples a{display:block;min-width:0}
.poster{aspect-ratio:16/10;position:relative;overflow:hidden;border-radius:13px;outline:1px solid var(--cr-line, #ffffff1a);outline-offset:-1px;transition:.2s}
.samples a:hover .poster{outline-color:var(--cr-line, #9ebafd)}
.poster span,time{position:absolute;font-size:11px;background:#090d17a8;border-radius:6px;padding:3px 7px;backdrop-filter:blur(9px);color:#fff}
.poster span{top:10px;left:10px}
time{bottom:9px;right:9px}
.caption{justify-content:space-between;margin-top:11px;gap:4px}
strong{font-size:14px;font-weight:550;overflow:hidden;white-space:nowrap;text-overflow:ellipsis}
.caption span{color:var(--cr-blue, #adc8fc);font-size:12px;flex:none;gap:4px}
.samples a:hover .caption span{color:var(--cr-blue, #fff)}
@media(max-width:1100px){.samples{grid-template-columns:repeat(3,minmax(0,1fr))}.welcome-copy{width:72%}}
@media(max-width:690px){
  .samples{grid-template-columns:repeat(2,minmax(0,1fr));row-gap:18px}
  .samples a:last-child,.credit,.caption svg{display:none}
  .welcome{align-items:end;min-height:378px}
  .welcome-copy{padding:19px;width:100%}
  .sky{left:0;bottom:26%}
  .sky:after{background:linear-gradient(0deg,var(--cr-panel, #101927) 0%,var(--cr-glass, #101927e8) 28%,transparent 94%)}
  .eyebrow{color:var(--cr-blue, #d3e7ff)}
  p{font-size:13px}
  .actions a{padding:10px 12px}
  .caption{margin-top:8px}
  strong{font-size:12px}
  .caption span{font-size:11px}
  header{margin-top:23px}
}
</style>
