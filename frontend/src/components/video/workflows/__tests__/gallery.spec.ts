import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { featured, published } from '../published'
import { posterFor } from '../posters'
import { filmSources } from '../filmSources'
import PublishedFilm from '../PublishedFilm.vue'
import WorkflowStudio from '../WorkflowStudio.vue'

vi.mock('vue-router', () => ({ useRoute: () => ({ query:{} }), useRouter: () => ({ replace:vi.fn() }) }))
vi.mock('@/api/imageWorkshop', () => ({ gallery:vi.fn(() => Promise.resolve([])) }))

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
  vi.restoreAllMocks()
})

function mockMedia() {
  vi.spyOn(HTMLMediaElement.prototype,'pause').mockImplementation(()=>{})
  vi.spyOn(HTMLMediaElement.prototype,'load').mockImplementation(()=>{})
  vi.stubEnv('VITE_GALLERY_MEDIA_ORIGIN','')
}

describe('video gallery', () => {
  it('has separate pinned MP4s for each hover preview and complete film', () => {
    for(const item of published){
      const previews=filmSources(item,'hover','')
      expect(previews).toHaveLength(1)
      expect(previews[0].url).toMatch(/^\/assets\/films\/.+-hover-[0-9a-f]{8}\.mp4$/)
      const play=filmSources(item,'player','')[0].url
      expect(play).toMatch(/^\/assets\/films\/.+-[0-9a-f]{8}\.mp4$/)
      expect(play).not.toBe(previews[0].url)
    }
  })

  it('lists all matching works immediately, without requesting remote previews', async () => {
    const studio=mount(WorkflowStudio, {
      props:{owner:42,page:'discover',active:true},
      global:{stubs:{RouterLink:true}},
    })
    const cards=studio.findAll('.deck .tile')
    expect(cards.length).toBe(published.length)
    expect(studio.text()).not.toContain('加载更多')
    expect(studio.findAll('.deck video')).toHaveLength(0)
    for(const [index,card] of cards.entries()){
      const image=card.get('.published-film img')
      expect(image.attributes('loading')).toBe('lazy')
      expect(image.attributes('src')).toBe(posterFor(published[index].id))
      expect(image.attributes('src')).not.toMatch(/^https?:/)
    }
    for(const film of featured)expect(posterFor(film.id,true)).not.toBe(posterFor(film.id))
    await studio.get('select[aria-label="按来源筛选"]').setValue(published[0].repoName)
    expect(studio.findAll('.deck .tile')).toHaveLength(published.filter(f=>f.repoName===published[0].repoName).length)
    studio.unmount()
  })

  it('autoplays only the muted banner and cycles on end without pointer events',async()=>{
    mockMedia()
    vi.stubGlobal('IntersectionObserver',undefined)
    vi.stubGlobal('matchMedia',()=>({matches:false}))
    vi.spyOn(document,'hidden','get').mockReturnValue(false)
    const play=vi.spyOn(HTMLMediaElement.prototype,'play').mockResolvedValue()
    const studio=mount(WorkflowStudio,{
      props:{owner:42,page:'discover',active:true},global:{stubs:{RouterLink:true}},
    })
    await nextTick()
    const video=studio.get('.feature video')
    expect(video.element).toMatchObject({muted:true,loop:false,playsInline:true})
    expect(studio.findAll('video')).toHaveLength(1)
    expect(play).toHaveBeenCalledOnce()
    await studio.get('[aria-label="暂停自动播放"]').trigger('click')
    await video.trigger('ended')
    expect(studio.get('.feature h1').text()).toBe(featured[0].title)
    await studio.get('[aria-label="继续自动播放"]').trigger('click')
    expect(play).toHaveBeenCalledTimes(2)
    for(let i=1;i<=featured.length;i++){
      await studio.get('.feature video').trigger('ended')
      await nextTick()
      expect(studio.get('.feature h1').text()).toBe(featured[i%featured.length].title)
    }
    await studio.setProps({active:false})
    await studio.get('.feature video').trigger('ended')
    expect(studio.get('.feature h1').text()).toBe(featured[0].title)
    studio.unmount()
  })

  it('respects reduced motion and lets the visitor explicitly enable playback',async()=>{
    mockMedia()
    vi.stubGlobal('IntersectionObserver',undefined)
    vi.stubGlobal('matchMedia',()=>({matches:true}))
    vi.spyOn(document,'hidden','get').mockReturnValue(false)
    const play=vi.spyOn(HTMLMediaElement.prototype,'play').mockResolvedValue()
    const studio=mount(WorkflowStudio,{
      props:{owner:42,page:'discover',active:true},global:{stubs:{RouterLink:true}},
    })
    await nextTick()
    expect(studio.find('video').exists()).toBe(false)
    await studio.get('[aria-label="继续自动播放"]').trigger('click')
    expect(play).toHaveBeenCalledOnce()
    studio.unmount()
  })

  it('waits for intentional hover, then keeps the still if the small clip fails', async () => {
    mockMedia()
    vi.useFakeTimers()
    vi.stubGlobal('IntersectionObserver',undefined)
    vi.stubGlobal('matchMedia',()=>({matches:false}))
    vi.spyOn(document,'hidden','get').mockReturnValue(false)
    const card=mount(PublishedFilm,{props:{item:published[0],active:true}})
    await card.setProps({hover:true})
    await vi.advanceTimersByTimeAsync(90)
    await card.setProps({hover:false})
    await vi.advanceTimersByTimeAsync(700)
    expect(card.find('.motion').exists()).toBe(false)
    await card.setProps({hover:true})
    await vi.advanceTimersByTimeAsync(700)
    await nextTick()
    expect(card.get('video.motion').attributes('src')).toMatch(/^\/assets\/films\/.+-hover-[0-9a-f]{8}\.mp4$/)
    await card.get('.motion').trigger('error')
    expect(card.find('.motion').exists()).toBe(false)
    expect(card.get('img').attributes('src')).toBe(posterFor(published[0].id))
    card.unmount()
  })

  it('keeps the poster and falls back to the mirror and original if local playback fails', async () => {
    mockMedia()
    const player=mount(PublishedFilm,{props:{item:published[1],active:true,player:true}})
    expect(player.get('video').attributes('poster')).toBe(posterFor(published[1].id))
    expect(player.get('video').attributes('src')).toBe(filmSources(published[1],'player')[0].url)
    await player.get('video').trigger('error')
    expect(player.get('video').attributes('src')).toBe(published[1].mirror)
    await player.get('video').trigger('error')
    expect(player.get('video').attributes('src')).toBe(published[1].video)
    await player.get('video').trigger('error')
    expect(player.find('video').exists()).toBe(false)
    expect(player.find('.offline').exists()).toBe(true)
    player.unmount()
  })

  it('does not use an old file for a changed upstream work or load originals while hovering', () => {
    const changed={...published[0],video:'https://example.test/changed.mp4'}
    expect(filmSources(changed,'hover')).toEqual([])
    expect(filmSources(changed,'player').map(s=>s.url)).toEqual([changed.mirror,changed.video])
    const clip=filmSources(published[0],'hover','')[0].url
    for(const bad of ['http://a.test','https://user@a.test','/abc','https://a.test/path','https://a.test?x=1']){
      expect(filmSources(published[0],'hover',bad).map(s=>s.url)).toEqual([clip])
    }
  })

  it('keeps native lazy loading and falls back to the bundled poster before hiding a broken image',async()=>{
    mockMedia()
    vi.stubEnv('VITE_GALLERY_MEDIA_ORIGIN','https://media.example.test/')
    const card=mount(PublishedFilm,{props:{item:published[0],active:true}})
    expect(card.get('img').attributes('src')).toContain('https://media.example.test/assets/images/posters/')
    expect(card.get('img').attributes('loading')).toBe('lazy')
    await card.get('img').trigger('error')
    expect(card.get('img').attributes('src')).toBe(posterFor(published[0].id))
    await card.get('img').trigger('error')
    expect(card.find('img').exists()).toBe(false)
    card.unmount()
  })

  it('switches a stalled CDN to the same-origin version, stopping the previous request',async()=>{
    mockMedia()
    vi.useFakeTimers()
    vi.stubEnv('VITE_GALLERY_MEDIA_ORIGIN','https://media.example.test/')
    const player=mount(PublishedFilm,{props:{item:published[0],active:true,player:true}})
    const local=filmSources(published[0],'player','')[0].url
    const previous=player.get('video').element
    expect(previous.src).toBe('https://media.example.test'+local)
    await vi.advanceTimersByTimeAsync(1900)
    expect(previous.hasAttribute('src')).toBe(false)
    expect(player.get('video').attributes('src')).toBe(local)
    await player.get('video').trigger('loadeddata')
    await vi.advanceTimersByTimeAsync(15000)
    expect(player.get('video').attributes('src')).toBe(local)
    await player.setProps({active:false})
    expect(player.find('video').exists()).toBe(false)
    player.unmount()
  })

  it('plays the WebP adaptations as video and retains the original animation as backup',async()=>{
    mockMedia()
    const item=published.find(row=>row.mediaType==='animation')!
    const player=mount(PublishedFilm,{props:{item,active:true,player:true}})
    expect(player.get('video').attributes('src')).toMatch(/^\/assets\/films\/.+\.mp4$/)
    await player.get('video').trigger('error')
    expect(player.get('img.motion').attributes('src')).toBe(item.video)
    player.unmount()
  })
})
