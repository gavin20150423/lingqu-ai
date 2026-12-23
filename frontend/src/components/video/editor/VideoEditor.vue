<template>
  <section
    ref="root"
    class="film-editor"
    aria-label="影片剪辑"
    tabindex="0"
    aria-keyshortcuts="Space Control+z Meta+z"
    @keydown="handleKey"
    @dragover.prevent
    @drop.prevent="drop"
  >
    <input
      ref="fileInput"
      hidden
      type="file"
      accept="video/mp4,.mp4,image/png,image/jpeg,image/webp"
      multiple
      @change="acceptFiles"
    />
    <input
      ref="musicInput"
      hidden
      type="file"
      accept="audio/mpeg,audio/mp4,audio/wav,audio/ogg,.m4a"
      @change="acceptMusic"
    />
    <header class="topline">
      <div class="project-name">
        <span class="brand"
          ><svg viewBox="0 0 24 24" aria-hidden="true">
            <path d="M3 10h18v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2zm0 0L2 6l18-4 1 4zm3-5 3 3m4-4 3 3" /></svg
        ></span>
        <input
          :value="project.title"
          aria-label="影片名称"
          maxlength="64"
          :disabled="locked"
          @change="rename"
        />
        <small>{{ dirty ? '未保存' : hasDraft ? '本机草稿' : '仅在本机处理' }}</small>
      </div>
      <div class="actions">
        <button
          class="ghost"
          title="撤销"
          aria-label="撤销"
          :disabled="locked || !undoStack.length"
          @click="history(-1)"
        >
          <svg viewBox="0 0 24 24"><path d="m9 5-6 6 6 6M4 11h10a6 6 0 0 1 6 6v2" /></svg>
        </button>
        <button
          class="ghost"
          title="重做"
          aria-label="重做"
          :disabled="locked || !redoStack.length"
          @click="history(1)"
        >
          <svg viewBox="0 0 24 24"><path d="m15 5 6 6-6 6m5-6H10a6 6 0 0 0-6 6v2" /></svg>
        </button>
        <button class="subtle" :disabled="locked || (!total && !hasDraft && !project.music)" @click="clear">
          <Icon name="trash" size="sm" />清空
        </button>
        <button class="subtle" :disabled="locked || !total || (!dirty && hasDraft)" @click="save">
          {{ saving ? '保存中' : '保存草稿' }}
        </button>
        <button v-if="!preview && !exporting" class="subtle" :disabled="locked || !total || !canExport" @click="render(true)">
          <Icon name="grid" size="sm" />成片存入素材库
        </button>
        <button v-if="!exporting" class="primary" :disabled="locked || !total || !canExport" @click="render()">
          <Icon name="download" size="sm" />导出 MP4
        </button>
        <button v-else class="primary" @click="cancelExport">取消{{ uploading ? '上传' : '导出' }} · {{ progress }}%</button>
      </div>
    </header>

    <p v-if="!canExport" class="notice" role="status">
      当前浏览器支持预览。导出 MP4 需要在本机或 HTTPS 地址使用支持 WebCodecs 的新版 Chrome 或 Edge。
    </p>
    <div v-if="notice" role="status" class="notice" :class="{ problem: error }">
      <Icon :name="error ? 'exclamationCircle' : 'checkCircle'" size="sm" />{{ notice }}
      <button class="ghost" aria-label="关闭提示" @click="notice = ''"><Icon name="x" size="sm" /></button>
    </div>
    <div v-if="exporting" class="progress" role="progressbar" :aria-valuenow="progress" aria-label="合成进度">
      <i :style="{ width: progress + '%' }" />
    </div>

    <div class="stage">
      <aside class="bin">
        <div class="section-head">
          <h3>
            剪辑素材 <small>{{ rows.length }}</small>
          </h3>
          <button v-if="!preview" class="accent" :disabled="locked" @click="picking=true">
            <Icon name="grid" size="xs" />素材库
          </button>
          <button class="accent" :disabled="locked" @click="fileInput?.click()">
            <Icon name="plus" size="xs" />导入
          </button>
        </div>
        <button v-if="!rows.length" class="bin-empty" :disabled="locked" @click="fileInput?.click()">
          <Icon name="upload" size="lg" /><b>{{ importing ? '正在读取素材' : '拖放或选择素材' }}</b>
          <span>MP4 · JPG · PNG · WebP</span>
        </button>
        <div v-else class="bin-list">
          <button
            v-for="row in rows"
            :key="row.clip.id"
            class="media-item"
            :class="{ active: row.index === index }"
            :disabled="locked"
            :title="row.clip.name"
            @click="select(row.index)"
          >
            <img :src="row.clip.thumbnail" alt="" />
            <span
              ><b>{{ row.clip.name }}</b
              ><small
                >{{ row.clip.image ? '图片' : '视频' }} · {{ duration(row.clip).toFixed(2) }} s</small
              ></span
            >
          </button>
        </div>
        <div class="music-panel">
          <div class="section-head">
            <h3>背景音乐</h3>
            <button
              v-if="project.music"
              class="ghost"
              :disabled="locked"
              aria-label="移除音乐"
              @click="patch({ music: null })"
            >
              <Icon name="x" size="sm" />
            </button>
          </div>
          <button class="track-button" :disabled="locked" @click="musicInput?.click()">
            <svg viewBox="0 0 24 24">
              <path d="M9 17V6l12-3v12M9 9l12-3" />
              <ellipse cx="6" cy="17" rx="3" ry="2.5" />
              <ellipse cx="18" cy="15" rx="3" ry="2.5" />
            </svg>
            <span>{{ project.music?.name || '添加音乐' }}</span>
          </button>
          <template v-if="project.music">
            <audio
              ref="musicPlayer"
              :src="musicUrl"
              :loop="project.music.loop"
              preload="metadata"
              @loadedmetadata="syncMusic"
            />
            <label class="range"
              >音量<input
                type="range"
                min="0"
                max="100"
                :disabled="locked"
                :value="project.music.volume * 100"
                @change="patch({ music: { ...project.music, volume: number($event) / 100 } })"
              /><small>{{ Math.round(project.music.volume * 100) }}%</small></label
            >
            <label class="check"
              ><input
                type="checkbox"
                :checked="project.music.loop"
                :disabled="locked"
                @change="patch({ music: { ...project.music, loop: !project.music.loop } })"
              />循环铺满时间线</label
            >
          </template>
        </div>
      </aside>

      <main class="monitor">
        <div class="monitor-head">
          <span><i></i>画面预览</span
          ><span>{{ size.width }} × {{ size.height }} · {{ project.fps }} fps</span>
        </div>
        <div class="view">
          <div v-if="active" class="frame" :style="frameStyle">
            <img v-if="active.image" :src="mediaUrl" :style="mediaStyle" alt="当前片段" />
            <video
              v-else
              ref="player"
              :src="mediaUrl"
              playsinline
              preload="auto"
              :style="mediaStyle"
              @loadedmetadata="sync"
              @ended="nextClip"
              @error="playbackError"
            />
            <span class="subtitle" :style="subtitleStyle">{{ active.caption }}</span>
            <canvas v-if="project.watermark.trim()" ref="mark" class="watermark" aria-hidden="true" />
          </div>
          <div v-else class="blank">
            <svg class="reel" viewBox="0 0 116 85" aria-hidden="true">
              <defs>
                <linearGradient id="vid-editor-beam" x2="1" y2="1">
                  <stop stop-color="#94f0fa" />
                  <stop offset="1" stop-color="#997dff" />
                </linearGradient>
              </defs>
              <g transform="rotate(-12 53 45)" opacity=".45">
                <rect x="13" y="8" width="78" height="51" rx="9" />
                <path d="M22 14h8m6 0h8m6 0h8m6 0h8m6 0h5" />
              </g>
              <rect x="25" y="20" width="78" height="51" rx="9" fill="#17213d" />
              <path d="M33 27h8m6 0h8m6 0h8m6 0h8m6 0h6M33 64h8m6 0h8m6 0h8m6 0h8m6 0h6" />
              <path d="m58 36 15 9-15 9Z" fill="url(#vid-editor-beam)" />
            </svg>
            <b>{{ importing ? '读取素材中…' : '从第一段画面开始' }}</b>
            <span>导入素材，或将生成的视频加入时间线</span>
            <div class="actions">
              <button class="subtle" :disabled="locked" @click="fileInput?.click()">
                <Icon name="plus" size="sm" />添加画面
              </button>
              <button class="subtle demo" :disabled="locked" @click="trySample">
                <Icon name="play" size="sm" />试剪示例
              </button>
            </div>
          </div>
        </div>
        <div class="transport">
          <button
            class="ghost"
            title="上一段"
            aria-label="上一段"
            :disabled="locked || !index"
            @click="select(index - 1)"
          >
            <svg viewBox="0 0 24 24"><path d="M5 5v14m14 0V5L8 12Z" /></svg>
          </button>
          <button
            class="play"
            :aria-label="playing ? '暂停' : '播放'"
            :disabled="locked || !active"
            @click="togglePlay"
          >
            <svg v-if="playing" viewBox="0 0 24 24"><path d="M8 5v14m8-14v14" stroke-width="4" /></svg>
            <Icon v-else name="play" />
          </button>
          <button
            class="ghost"
            title="下一段"
            aria-label="下一段"
            :disabled="locked || index >= rows.length - 1"
            @click="select(index + 1)"
          >
            <svg viewBox="0 0 24 24"><path d="M19 5v14M5 19V5l11 7Z" /></svg>
          </button>
          <input
            aria-label="预览进度"
            type="range"
            min="0"
            :max="total || 1"
            step="0.01"
            :disabled="!total || locked"
            :value="position"
            @input="seek(number($event))"
          />
          <span
            >{{ clock(position) }} <small>/ {{ clock(total) }}</small></span
          >
        </div>
      </main>

      <aside class="inspector">
        <div class="tabs">
          <button :aria-pressed="tab === 'project'" @click="tab = 'project'">画布</button>
          <button :disabled="!active" :aria-pressed="tab === 'clip'" @click="tab = 'clip'">片段</button>
          <button :disabled="!active" :aria-pressed="tab === 'text'" @click="tab = 'text'">字幕</button>
          <button :disabled="!active" :aria-pressed="tab === 'mark'" @click="tab = 'mark'">水印</button>
        </div>
        <fieldset :disabled="locked" class="settings">
          <template v-if="tab === 'project' || !active">
            <h3>画幅比例</h3>
            <div class="ratios">
              <button
                v-for="ratio in ratios"
                :key="ratio"
                :aria-pressed="ratio === project.ratio"
                @click="patch({ ratio })"
              >
                <span><i :style="aspectIcon(ratio)"></i></span>{{ ratio }}
              </button>
            </div>
            <label
              >分辨率<select
                aria-label="分辨率"
                :value="project.size"
                @change="patch({ size: number($event) as Project['size'] })"
              >
                <option v-for="n in [480, 720, 1080]" :key="n" :value="n">{{ n }}p</option>
              </select></label
            >
            <label
              >帧率<select
                aria-label="帧率"
                :value="project.fps"
                @change="patch({ fps: number($event) as Project['fps'] })"
              >
                <option v-for="n in [24, 25, 30]" :key="n" :value="n">{{ n }} fps</option>
              </select></label
            >
            <label class="color"
              >画布底色<input
                type="color"
                :value="project.background"
                @change="patch({ background: value($event) })"
            /></label>
          </template>
          <template v-else-if="tab === 'clip'">
            <h3>裁切时间 <small>秒</small></h3>
            <label v-if="!active.image"
              >入点<input
                type="number"
                :value="+active.start.toFixed(3)"
                min="0"
                :max="active.end - 0.1"
                step="0.1"
                @change="trim('start', $event)"
            /></label>
            <label
              >{{ active.image ? '时长' : '出点'
              }}<input
                type="number"
                :value="+active.end.toFixed(3)"
                :min="active.start + 0.1"
                :max="active.length"
                step="0.1"
                @change="trim('end', $event)"
            /></label>
            <template v-if="!active.image">
              <label
                >播放速度<select :value="active.speed" @change="updateClip({ speed: number($event) })">
                  <option v-for="speed in [0.5, 0.75, 1, 1.25, 1.5, 2]" :key="speed" :value="speed">
                    {{ speed }}×
                  </option>
                </select></label
              >
              <label class="range"
                >原声<input
                  type="range"
                  min="0"
                  max="100"
                  :value="active.volume * 100"
                  @change="updateClip({ volume: number($event) / 100 })"
                /><small>{{ Math.round(active.volume * 100) }}%</small></label
              >
            </template>
            <label
              >镜头效果<select
                aria-label="镜头效果"
                :value="active.motion || 'none'"
                @change="updateClip({ motion: value($event) as Clip['motion'] })"
              >
                <option value="none">无</option>
                <option value="zoomIn">缓慢推进</option>
                <option value="zoomOut">缓慢拉远</option>
                <option value="fade">淡入淡出</option>
              </select></label
            >
            <label class="check"
              ><input
                type="checkbox"
                :checked="active.fill"
                @change="updateClip({ fill: !active.fill })"
              />铺满画布并居中裁切</label
            >
            <label class="check"
              ><input
                type="checkbox"
                :checked="active.flip"
                @change="updateClip({ flip: !active.flip })"
              />水平镜像</label
            >
            <button
              class="subtle"
              @click="
                updateClip({
                  start: 0,
                  end: active.image ? 4 : active.length,
                  speed: 1,
                  volume: 1,
                  fill: false,
                  flip: false,
                  motion: 'none'
                })
              "
            >
              重置片段
            </button>
          </template>
          <template v-else-if="tab === 'mark'">
            <h3>
              全片水印 <small>{{ project.watermark.length }} / 32</small>
            </h3>
            <input
              type="text"
              aria-label="水印文字"
              :value="project.watermark"
              maxlength="32"
              placeholder="输入署名或品牌名称"
              @input="editText($event, true)"
            />
            <label
              >位置<select
                aria-label="水印位置"
                :value="project.corner"
                @change="patch({ corner: value($event) as Project['corner'] })"
              >
                <option value="topRight">右上角</option>
                <option value="topLeft">左上角</option>
                <option value="bottomRight">右下角</option>
                <option value="bottomLeft">左下角</option>
              </select></label
            >
            <label class="range"
              >不透明度<input
                type="range"
                min="0"
                max="100"
                :value="project.opacity * 100"
                @change="patch({ opacity: number($event) / 100 })"
              /><small>{{ Math.round(project.opacity * 100) }}%</small></label
            >
            <button class="subtle" :disabled="!project.watermark" @click="patch({ watermark: '' })">
              移除水印
            </button>
          </template>
          <template v-else>
            <h3>
              片段字幕 <small>{{ active.caption.length }} / 180</small>
            </h3>
            <textarea
              aria-label="片段字幕"
              :value="active.caption"
              maxlength="180"
              rows="4"
              placeholder="输入文字，在整个片段中显示"
              @input="editText"
            />
            <label class="color"
              >文字颜色<input
                type="color"
                :value="project.fontColor"
                @change="patch({ fontColor: value($event) })"
            /></label>
            <label class="range"
              >字号<input
                type="range"
                min="3"
                max="9"
                step=".5"
                :value="project.fontSize"
                @change="patch({ fontSize: number($event) })"
              /><small>{{ project.fontSize }}</small></label
            >
            <small>字号与颜色应用于全片。拆分片段可调整字幕的出现时间。</small>
            <button class="subtle" :disabled="!hasCaptions" @click="exportSubs">
              <Icon name="download" size="sm" />导出 SRT 字幕
            </button>
          </template>
        </fieldset>
      </aside>
    </div>

    <div class="rail">
      <div class="rail-head">
        <h3>
          时间线 <small>{{ rows.length }} 个片段</small>
        </h3>
        <div class="actions">
          <button
            class="subtle"
            :disabled="locked || !canSplit"
            title="在播放头处拆分，片段两端各需保留至少 0.1 秒"
            @click="splitClip"
          >
            <svg viewBox="0 0 24 24">
              <circle cx="6" cy="6" r="3" />
              <circle cx="6" cy="18" r="3" />
              <path d="M8 8l13 12M8 16l13-12" /></svg
            >拆分
          </button>
          <button class="subtle" :disabled="locked || !active" @click="duplicate">
            <Icon name="copy" size="xs" />复制
          </button>
          <button
            class="ghost"
            aria-label="向前移动"
            title="向前移动"
            :disabled="locked || !index"
            @click="move(index, index - 1)"
          >
            <Icon name="arrowLeft" size="sm" />
          </button>
          <button
            class="ghost"
            aria-label="向后移动"
            title="向后移动"
            :disabled="locked || index >= rows.length - 1"
            @click="move(index, index + 1)"
          >
            <Icon name="arrowRight" size="sm" />
          </button>
          <button
            class="ghost"
            aria-label="移除片段"
            title="移除片段"
            :disabled="locked || !active"
            @click="remove"
          >
            <Icon name="trash" size="sm" />
          </button>
        </div>
        <label class="zoom"
          ><Icon name="search" size="xs" /><input
            type="range"
            min="6"
            max="60"
            v-model.number="zoom"
            aria-label="时间线缩放"
        /></label>
      </div>
      <div ref="lane" class="lane">
        <div v-if="!rows.length" class="empty-lane">
          <Icon name="plus" size="sm" />添加素材后，拖动片段调整顺序
        </div>
        <div v-else class="strip" :style="{ width: railWidth + 'px' }">
          <div class="ruler" title="拖动定位播放头" @pointerdown="scrub" @pointermove="scrub">
            <span v-for="item in blocks" :key="item.clip.id" :style="{ width: item.width + 'px' }">{{
              clock(item.start)
            }}</span>
          </div>
          <div class="video-track">
            <button
              v-for="item in blocks"
              :key="item.clip.id"
              :class="{ active: index === item.index, reorder: dragTarget === item.index }"
              :style="{ width: item.width + 'px' }"
              :draggable="!locked"
              :disabled="locked"
              :title="item.clip.name"
              @dragstart="startMove(item.index, $event)"
              @dragover.prevent="dragTarget = item.index"
              @dragend="dragTarget = -1"
              @drop.prevent.stop="endMove(item.index, $event)"
              @click="seekClip(item, $event)"
            >
              <img :src="item.clip.thumbnail" alt="" />
              <span>{{ item.index + 1 }} · {{ item.clip.name }}</span>
              <small>{{ duration(item.clip).toFixed(2) }}s</small>
            </button>
          </div>
          <div v-if="hasCaptions" class="sub-track">
            <button
              v-for="item in blocks"
              :key="item.clip.id"
              :disabled="locked"
              :style="{ width: item.width + 'px' }"
              :class="{ filled: item.clip.caption }"
              @click="selectSubtitle(item.index)"
            >
              {{ item.clip.caption || '+ 字幕' }}
            </button>
          </div>
          <button v-if="project.music" class="music-lane" :disabled="locked" @click="musicInput?.click()">
            {{ project.music.name }}
          </button>
          <div class="needle" :style="{ left: needle + 'px' }"></div>
        </div>
        <button
          v-if="rows.length"
          class="append"
          aria-label="追加素材"
          title="追加素材"
          :disabled="locked"
          @click="fileInput?.click()"
        >
          <Icon name="plus" />
        </button>
      </div>
    </div>
    <footer>
      <span>在浏览器内剪辑 · 草稿仅保存在本机</span
      ><a href="https://github.com/WebAV-Tech/WebAV" target="_blank" rel="noopener noreferrer"
        >WebAV <Icon name="externalLink" size="xs"
      /></a>
    </footer>
    <MediaPicker v-if="picking" :kinds="['image','video','audio']" :max="1" @close="picking=false" @select="useLibrary"/>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { mediaLibrary, type MediaAsset } from '@/api/mediaLibrary'
import { mediaAccessError } from '@/api/mediaAccess'
import MediaPicker from '@/components/media/MediaPicker.vue'
import { useVideoPreview } from '../videoPreview'
import { fetchArtwork } from '@/utils/publicMedia'
import { maxShots, maxWorkflowSeconds } from '../storyboard'
import {
  newProject,
  arrange,
  duration,
  dimensions,
  reorder,
  split,
  clock,
  captions,
  motionAt,
  type Project,
  type Clip
} from './timeline'
import { exportProject, supported } from './render'
import { deleteDraft, drawWatermark, readDraft, readMedia, saveDraft, validateMusic } from './media'

const props = defineProps<{ owner: number }>()
const preview = useVideoPreview()
const picking = ref(false)
const uploading = ref(false)
const project = shallowRef<Project>(newProject())
const saved = shallowRef<Project>()
const undoStack = shallowRef<Project[]>([])
const redoStack = shallowRef<Project[]>([])
const root = ref<HTMLElement>()
const lane = ref<HTMLElement>()
const player = ref<HTMLVideoElement>()
const musicPlayer = ref<HTMLAudioElement>()
const fileInput = ref<HTMLInputElement>()
const musicInput = ref<HTMLInputElement>()
const tab = ref<'project' | 'clip' | 'text' | 'mark'>('project')
const mark = ref<HTMLCanvasElement>()
const index = ref(0)
const localTime = ref(0)
const playing = ref(false)
const notice = ref('')
const error = ref(false)
const progress = ref(0)
const exporting = ref(false)
const importing = ref(false)
const restoring = ref(false)
const saving = ref(false)
const locked = computed(() => saving.value || restoring.value || importing.value || exporting.value)
const mediaUrl = ref('')
const musicUrl = ref('')
const zoom = ref(22)
const dragTarget = ref(-1)
const ratios: Project['ratio'][] = ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9']
const canExport = supported()
const size = computed(() => dimensions(project.value))
const rows = computed(() => arrange(project.value.clips))
const active = computed(() => project.value.clips[index.value])
const total = computed(() => rows.value[rows.value.length - 1]?.end ?? 0)
const position = computed(() => (rows.value[index.value]?.start || 0) + localTime.value)
const canSplit = computed(
  () => !!active.value && localTime.value >= 0.1 && duration(active.value) - localTime.value >= 0.1
)
const dirty = computed(
  () => project.value !== saved.value && !!(total.value || saved.value?.clips.length || project.value.music)
)
const hasDraft = computed(() => !!saved.value)
const hasCaptions = computed(() => project.value.clips.some((c) => c.caption.trim()))
const frameStyle = computed(() => {
  const ratio = size.value.width / size.value.height
  return {
    aspectRatio: String(ratio),
    width: 'min(100%, ' + ratio * 100 + 'cqh)',
    backgroundColor: project.value.background
  }
})
const mediaStyle = computed(() => {
  const clip = active.value
  const { scale, opacity } = motionAt(clip.motion, localTime.value / duration(clip))
  return {
    objectFit: clip.fill ? ('cover' as const) : ('contain' as const),
    opacity,
    transform: 'scale(' + scale + ')' + (clip.flip ? ' scaleX(-1)' : '')
  }
})
watch(
  [mark, project],
  () => {
    if (mark.value) drawWatermark(mark.value, project.value)
  },
  { flush: 'post' }
)
const subtitleStyle = computed(() => ({
  color: project.value.fontColor,
  fontSize: project.value.fontSize + 'cqmin'
}))
const blocks = computed(() => {
  let left = 0
  return rows.value.map((row) => {
    const width = Math.max(92, duration(row.clip) * zoom.value)
    const item = { ...row, width, left }
    left += width
    return item
  })
})
type Block = (typeof blocks.value)[number]
const railWidth = computed(() => blocks.value.reduce((sum, b) => sum + b.width, 0))
const needle = computed(() => {
  const b = blocks.value[index.value]
  return b ? b.left + (localTime.value / duration(b.clip)) * b.width : 0
})
function value(e: Event) {
  return (e.target as HTMLInputElement).value
}
function number(e: Event) {
  return Number(value(e))
}
function aspectIcon(ratio: Project['ratio']) {
  const [w, h] = ratio.split(':').map(Number)
  return { width: Math.min(25, (18 * w) / h) + 'px', height: Math.min(18, (25 * h) / w) + 'px' }
}
function toast(message: string, alert = false) {
  error.value = alert
  notice.value = message
}
function replaceUrl(which: typeof mediaUrl, blob?: Blob) {
  if (which.value) URL.revokeObjectURL(which.value)
  which.value = blob ? URL.createObjectURL(blob) : ''
}
watch(
  () => active.value?.blob,
  (blob) => replaceUrl(mediaUrl, blob)
)
watch(
  () => project.value.music?.blob,
  (blob) => replaceUrl(musicUrl, blob)
)
watch(
  needle,
  (left) => {
    if (!lane.value) return
    const el = lane.value
    if (left < el.scrollLeft || left > el.scrollLeft + el.clientWidth - 8)
      el.scrollLeft = Math.max(0, left - el.clientWidth / 3)
  },
  { flush: 'post' }
)

let frame = 0
let imageStart = 0
function pause() {
  playing.value = false
  cancelAnimationFrame(frame)
  player.value?.pause()
  musicPlayer.value?.pause()
}
function playbackError() {
  pause()
  toast('浏览器无法预览当前视频，请检查文件编码。', true)
}
function syncMusic() {
  const audio = musicPlayer.value
  const music = project.value.music
  if (!audio || !music || !Number.isFinite(audio.duration) || audio.duration <= 0) return
  audio.volume = music.volume
  audio.currentTime = music.loop ? position.value % audio.duration : Math.min(position.value, audio.duration)
  if (playing.value && (music.loop || position.value < audio.duration)) {
    void audio.play().catch((err) => {
      if (err.name !== 'AbortError' && playing.value) toast('背景音乐无法播放，请更换文件。', true)
    })
  }
}
function sync() {
  const clip = active.value
  if (!clip) return
  cancelAnimationFrame(frame)
  const video = player.value
  syncMusic()
  if (!clip.image) {
    if (!video || !video.readyState) return
    video.playbackRate = clip.speed
    video.volume = clip.volume
    video.preservesPitch = false
    video.currentTime = Math.min(clip.end, clip.start + localTime.value * clip.speed)
    if (playing.value)
      void video.play().catch((err) => {
        if (err.name !== 'AbortError' && playing.value && player.value === video) playbackError()
      })
  } else imageStart = performance.now() - localTime.value * 1000
  if (playing.value) frame = requestAnimationFrame(tick)
}
function tick() {
  if (!playing.value || !active.value) return
  const clip = active.value
  localTime.value = clip.image
    ? (performance.now() - imageStart) / 1000
    : Math.max(0, ((player.value?.currentTime || 0) - clip.start) / clip.speed)
  if (localTime.value >= duration(clip)) nextClip()
  else frame = requestAnimationFrame(tick)
}
function nextClip() {
  if (!playing.value) return
  if (index.value + 1 < rows.value.length) {
    const old = active.value.blob
    index.value++
    localTime.value = 0
    if (old === active.value.blob || active.value.image) nextTick(sync)
  } else {
    pause()
    localTime.value = duration(active.value)
  }
}
function togglePlay() {
  if (!active.value || locked.value) return
  if (playing.value) return pause()
  if (position.value >= total.value - 0.001) {
    index.value = 0
    localTime.value = 0
  }
  playing.value = true
  nextTick(sync)
}
function select(at: number, offset = 0) {
  if (!rows.value[at]) return
  pause()
  index.value = at
  localTime.value = Math.max(0, Math.min(duration(active.value), offset))
  nextTick(sync)
}
function selectSubtitle(at: number) {
  select(at)
  tab.value = 'text'
}
function seek(time: number) {
  const row = rows.value.find((row) => row.end > time) || rows.value[rows.value.length - 1]
  if (row) select(row.index, time - row.start)
}
function seekClip(item: Block, event: MouseEvent) {
  const box = (event.currentTarget as HTMLElement).getBoundingClientRect()
  select(item.index, event.detail ? (duration(item.clip) * (event.clientX - box.left)) / box.width : 0)
  tab.value = 'clip'
}
function scrub(event: PointerEvent) {
  const ruler = event.currentTarget as HTMLElement
  if (locked.value || !event.isPrimary || !blocks.value.length) return
  if (event.type === 'pointerdown' && event.button === 0) ruler.setPointerCapture(event.pointerId)
  if (!ruler.hasPointerCapture(event.pointerId)) return
  const x = event.clientX - ruler.getBoundingClientRect().left
  const item = blocks.value.find((b) => x < b.left + b.width) || blocks.value[blocks.value.length - 1]
  select(item.index, ((x - item.left) / item.width) * duration(item.clip))
}

let lastTextTime = 0
let lastTextId = ''
function patch(change: Partial<Project>, at = index.value, offset = localTime.value, merge = false) {
  pause()
  if (!merge) undoStack.value = [...undoStack.value.slice(-29), project.value]
  redoStack.value = []
  project.value = { ...project.value, ...change }
  if (!merge) lastTextTime = 0
  notice.value = ''
  index.value = 0
  localTime.value = 0
  if (total.value) select(Math.min(rows.value.length - 1, at), offset)
  else tab.value = 'project'
}
function history(direction: number) {
  const source = direction < 0 ? undoStack : redoStack
  const dest = direction < 0 ? redoStack : undoStack
  const previous = source.value[source.value.length - 1]
  if (!previous) return
  pause()
  source.value = source.value.slice(0, -1)
  dest.value = [...dest.value, project.value]
  project.value = previous
  lastTextTime = 0
  notice.value = ''
  index.value = Math.min(index.value, Math.max(0, rows.value.length - 1))
  localTime.value = 0
  if (!active.value) tab.value = 'project'
  nextTick(sync)
}
function rename(e: Event) {
  const name = value(e).trim() || '未命名影片'
  ;(e.target as HTMLInputElement).value = name
  if (name !== project.value.title) patch({ title: name })
}
function updateClip(change: Partial<Clip>, at = localTime.value, merge = false) {
  const clips = project.value.clips.slice()
  clips[index.value] = { ...active.value, ...change }
  patch({ clips }, index.value, at, merge)
}
function editText(event: Event, watermark = false) {
  const id = watermark ? 'mark' : active.value.id
  const merge = lastTextId === id && lastTextTime > 0 && performance.now() - lastTextTime < 800
  if (watermark) patch({ watermark: value(event) }, index.value, localTime.value, merge)
  else updateClip({ caption: value(event) }, localTime.value, merge)
  lastTextId = id
  lastTextTime = performance.now()
}
function trim(field: 'start' | 'end', event: Event) {
  const el = event.target as HTMLInputElement
  const v = el.valueAsNumber
  if (!Number.isFinite(v) || v < Number(el.min) || v > Number(el.max)) {
    el.value = String(+active.value[field].toFixed(3))
    toast('裁切范围超出素材长度，请至少保留 0.1 秒。', true)
    return
  }
  updateClip({ [field]: v }, 0)
}
function splitClip() {
  const clips = split(project.value.clips, index.value, localTime.value, crypto.randomUUID())
  if (clips !== project.value.clips) patch({ clips }, index.value + 1, 0)
}
function duplicate() {
  const clips = project.value.clips.slice()
  clips.splice(index.value + 1, 0, { ...active.value, id: crypto.randomUUID() })
  patch({ clips }, index.value + 1, 0)
}
function remove() {
  patch({ clips: project.value.clips.filter((_, n) => n !== index.value) }, index.value, 0)
}
function move(source: number, to: number) {
  const clips = reorder(project.value.clips, source, to)
  if (clips !== project.value.clips) patch({ clips }, to, 0)
}
function startMove(at: number, event: DragEvent) {
  if (event.dataTransfer) event.dataTransfer.setData('application/x-lingqu-clip', String(at))
}
function endMove(to: number, event: DragEvent) {
  dragTarget.value = -1
  if (locked.value) return
  const source = event.dataTransfer?.getData('application/x-lingqu-clip')
  if (source) move(Number(source), to)
  else drop(event)
}
function handleKey(e: KeyboardEvent) {
  if (locked.value || e.isComposing || (e.target as HTMLElement)?.closest('input,textarea,select,button'))
    return
  if (e.code === 'Space') {
    e.preventDefault()
    togglePlay()
  }
  if (e.code === 'KeyZ' && (e.ctrlKey || e.metaKey)) {
    e.preventDefault()
    history(e.shiftKey ? 1 : -1)
  }
}

let epoch = 0
let ready = Promise.resolve()
let controller: AbortController | undefined
async function restore(owner: number) {
  epoch++
  const here = epoch
  controller?.abort()
  pause()
  project.value = newProject()
  saved.value = undefined
  index.value = 0
  localTime.value = 0
  importing.value = false
  picking.value = false
  uploading.value = false
  exporting.value = false
  saving.value = false
  notice.value = ''
  undoStack.value = []
  redoStack.value = []
  tab.value = 'project'
  if (!owner) {
    restoring.value = false
    return
  }
  restoring.value = true
  try {
    const draft = await readDraft(owner)
    if (here === epoch && draft) {
      saved.value = project.value = { ...newProject(), ...draft }
      nextTick(sync)
    }
  } catch {
    if (here === epoch) toast('本机草稿读取失败，仍可导入素材和导出影片。', true)
  } finally {
    if (here === epoch) restoring.value = false
  }
}
watch(
  () => props.owner,
  (owner) => {
    ready = restore(owner)
  },
  { immediate: true }
)
async function save() {
  const here = epoch
  saving.value = true
  pause()
  try {
    await saveDraft(props.owner, project.value)
    if (here !== epoch) return
    saved.value = project.value
    toast('草稿已保存在此浏览器，再次打开剪辑页可继续制作。')
  } catch {
    if (here === epoch) toast('无法保存草稿，请检查此浏览器的可用存储空间。', true)
  } finally {
    if (here === epoch) saving.value = false
  }
}
async function clear() {
  if (!window.confirm('清空当前时间线和本机保存的草稿？此操作无法撤销。')) return
  pause()
  const here = epoch
  saving.value = true
  try {
    if (hasDraft.value) await deleteDraft(props.owner)
    if (here !== epoch) return
    project.value = newProject()
    saved.value = undefined
    undoStack.value = []
    redoStack.value = []
    notice.value = ''
    index.value = 0
    localTime.value = 0
    tab.value = 'project'
  } catch {
    if (here === epoch) toast('删除本机草稿失败，请稍后重试。', true)
  } finally {
    if (here === epoch) saving.value = false
  }
}

async function importFiles(files: Array<{ blob: Blob; name: string }>) {
  const here = epoch
  await ready
  if (here !== epoch || !files.length) return
  if (locked.value) {
    toast('当前正在处理素材，请完成后重新添加。', true)
    return
  }
  importing.value = true
  pause()
  const added: Clip[] = []
  const errors: string[] = []
  try {
    for (const { blob, name } of files) {
      if (here !== epoch) return
      try {
        added.push(await readMedia(blob, name))
      } catch (e) {
        errors.push(name + ' · ' + (e instanceof Error && e.name === 'Error' ? e.message : '文件无法读取。'))
      }
    }
    if (here !== epoch) return
    if (added.length) {
      patch({ clips: [...project.value.clips, ...added] }, rows.value.length, 0)
      tab.value = 'clip'
    }
    if (errors.length) toast(errors.join(' / '), true)
  } finally {
    if (here === epoch) importing.value = false
  }
}
function importVideo(blob: Blob, name: string): Promise<void> {
  return importFiles([{ blob, name }])
}

type WorkflowFrame = Pick<Clip, 'blob' | 'name' | 'caption'> & {
  motion: NonNullable<Clip['motion']>
  seconds: number
}

async function importSequence(sequence: WorkflowFrame[], ratio: string): Promise<boolean> {
  const here = epoch
  await ready
  if (here !== epoch || !props.owner) return false
  if (locked.value) {
    toast('正在处理其他素材，请稍后再导入工作流。', true)
    return false
  }
  if (!Array.isArray(sequence) || !sequence.length || sequence.length > maxShots) {
    toast('请一次导入 1 至 50 个工作流镜头。', true)
    return false
  }
  const targetRatio = ratios.find((value) => value === ratio)
  if (!targetRatio) {
    toast('当前画幅不支持试剪，请重新选择画幅。', true)
    return false
  }
  const added: Clip[] = []
  importing.value = true
  pause()
  try {
    // Decode one image at a time. Commit only after all frames have loaded,
    // so a failed transfer cannot leave a half-written sequence in the draft.
    for (const row of sequence) {
      if (
        !row?.blob?.size ||
        !/^image\/(png|jpeg|webp)$/i.test(row.blob.type) ||
        typeof row.name !== 'string' || !row.name.trim() ||
        typeof row.caption !== 'string' || row.caption.length > 180 ||
        !Number.isInteger(row.seconds) || row.seconds < 1 || row.seconds > maxWorkflowSeconds ||
        !['zoomIn', 'zoomOut', 'fade', 'none'].includes(row.motion)
      ) {
        toast('请检查镜头 ' + (added.length + 1) + ' 的图片、时长、字幕和动效。', true)
        return false
      }
      const { blob, name, seconds, caption, motion } = row
      const clip = await readMedia(blob, name)
      if (here !== epoch) return false
      added.push({ ...clip, end: seconds, caption, motion, fill: true })
    }
    const previous = project.value
    const pristine = !previous.clips.length && !saved.value && !undoStack.value.length && !previous.music
    patch({
      clips: [...previous.clips, ...added],
      ratio: pristine ? targetRatio : previous.ratio
    }, previous.clips.length, 0)
    tab.value = 'clip'
    const keptRatio = project.value.ratio !== targetRatio
    toast('已加入 ' + added.length + ' 个镜头' + (keptRatio ? '，沿用当前项目的 ' + previous.ratio + ' 画幅。' : '。'))
    return true
  } catch {
    if (here === epoch) toast('镜头 ' + (added.length + 1) + ' 的图片无法读取，原时间线已保留。', true)
    return false
  } finally {
    if (here === epoch) importing.value = false
  }
}
defineExpose({ importVideo, importSequence, dirty, exporting })

async function trySample() {
  if (locked.value || rows.value.length) return
  const here = epoch
  importing.value = true
  try {
    const shots = [
      { asset: 'tide', name: '星海来客', caption: '鲸群穿过云海', motion: 'zoomIn' },
      { asset: 'spire', name: '寂静信号', caption: '远方的山谷，传来一束信号', motion: 'zoomOut' }
    ] as const
    const clips = await Promise.all(
      shots.map(async ({ asset, name, caption, motion }) => {
        const response = await fetchArtwork('/brand/home/' + asset + '.webp')
        if (!response.ok) throw Error('示例图片读取失败')
        const clip = await readMedia(await response.blob(), name + '.webp')
        return { ...clip, caption, motion, fill: true }
      })
    )
    if (here !== epoch || rows.value.length) return
    patch({ clips }, 0, 0)
    tab.value = 'clip'
  } catch {
    if (here === epoch) toast('示例素材读取失败，请重试或导入自己的素材。', true)
  } finally {
    if (here === epoch) importing.value = false
  }
  if (here === epoch && root.value?.offsetWidth && !playing.value && active.value) togglePlay()
}
async function useLibrary([item]: MediaAsset[]) {
  picking.value = false
  if (!item || !props.owner || locked.value || preview) return
  if (item.kind === 'video' && item.mime !== 'video/mp4') {
    toast('剪辑仅支持 MP4 视频，请选择其他素材。', true)
    return
  }
  const here = epoch
  importing.value = true
  pause()
  controller = new AbortController()
  try {
    const file = await mediaLibrary.file(item, controller.signal)
    if (here !== epoch) return
    importing.value = false
    if (item.kind === 'audio') await setMusic(file)
    else await importVideo(file, file.name)
  } catch (error) {
    const message = mediaAccessError(error)
    if (here === epoch && message) toast(message, true)
  } finally {
    if (here === epoch) {
      importing.value = false
      controller = undefined
    }
  }
}
function acceptFiles(event: Event) {
  const input = event.target as HTMLInputElement
  const files = Array.from(input.files || [])
  input.value = ''
  void importFiles(files.map((blob) => ({ blob, name: blob.name })))
}
function drop(event: DragEvent) {
  if (locked.value) return
  const files = Array.from(event.dataTransfer?.files || [])
  if (files.length === 1 && files[0].type.startsWith('audio/')) void setMusic(files[0])
  else void importFiles(files.map((blob) => ({ blob, name: blob.name })))
}
function acceptMusic(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (file) void setMusic(file)
}
async function setMusic(blob: File) {
  const here = epoch
  pause()
  importing.value = true
  try {
    await validateMusic(blob)
    if (here === epoch) patch({ music: { blob, name: blob.name, volume: 0.3, loop: true } })
  } catch {
    if (here === epoch) toast('音乐无法读取，请使用浏览器支持的音频。', true)
  } finally {
    if (here === epoch) importing.value = false
  }
}

function download(blob: Blob, suffix: string) {
  const link = document.createElement('a')
  const url = URL.createObjectURL(blob)
  link.href = url
  link.download = project.value.title.replace(/[\\/:*?"<>|]/g, '-') + suffix
  try {
    link.click()
  } finally {
    setTimeout(() => URL.revokeObjectURL(url), 60000)
  }
}
function exportSubs() {
  download(new Blob([captions(project.value.clips)], { type: 'text/plain;charset=utf-8' }), '.srt')
}
function cancelExport() {
  controller?.abort()
}
async function render(store = false) {
  if (locked.value || !total.value || (store && (preview || !props.owner))) return
  pause()
  const here = epoch
  notice.value = ''
  exporting.value = true
  progress.value = 0
  controller = new AbortController()
  const signal = controller.signal
  try {
    const result = await exportProject(project.value, signal, (n) => {
      if (here === epoch) progress.value = Math.round(n * 100)
    })
    if (signal.aborted || here !== epoch) return
    if (store) {
      uploading.value = true
      progress.value = 0
      const file = new File([result], project.value.title.replace(/[/\\]/g,'-') + '.mp4', {type:'video/mp4'})
      await mediaLibrary.upload(file, {
        signal,
        onProgress: value => { if (here === epoch) progress.value = value },
      })
      if (here===epoch) toast('已将 MP4 成片保存到素材库。')
      return
    }
    download(result, '.mp4')
    toast('已导出 MP4 · ' + (result.size / 1048576).toFixed(2) + ' MB')
  } catch (e) {
    if (here !== epoch) return
    if (signal.aborted) toast('已取消导出，时间线仍然保留。')
    else if (uploading.value) toast('保存成片失败，请检查素材库空间或导出 MP4 到本机。', true)
    else
      toast(
        e instanceof Error && /^(此浏览器|请在 HTTPS|导出未完成)/.test(e.message)
          ? e.message
          : '合成失败，请确认视频为 H.264 MP4、音轨为 AAC，或尝试降低分辨率。',
        true
      )
  } finally {
    if (here === epoch) {
      exporting.value = false
      uploading.value = false
      controller = undefined
    }
  }
}

let observer: ResizeObserver | undefined
onMounted(() => {
  if (root.value && typeof ResizeObserver !== 'undefined') {
    observer = new ResizeObserver((entries) => {
      if (!entries[0]?.contentRect.width) pause()
    })
    observer.observe(root.value)
  }
})
onBeforeUnmount(() => {
  epoch++
  pause()
  observer?.disconnect()
  controller?.abort()
  replaceUrl(mediaUrl)
  replaceUrl(musicUrl)
})
</script>

<style scoped src="./video-editor.css"></style>
