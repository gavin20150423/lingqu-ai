<template>
  <div class="markdown" :class="{ streaming }" :aria-busy="streaming" v-html="html" />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import { sourceURL, type Source } from '@/api/studioChat'

const props = defineProps<{ content:string; sources?:Source[]; streaming:boolean }>()

// The active response can update many times a second. Keep rendered history
// cached, and sanitize every partial response just like a completed answer.
const html = computed(() => markdown(props.content, props.sources))

function markdown(content:string,sources?:Source[]){
  const root=DOMPurify.sanitize(marked.parse(content,{async:false,breaks:true}),{
    ALLOWED_TAGS:['a','pre','code','p','em','strong','br','ul','li','ol','h1','h2','h3','h4','blockquote','table','tr','th','td','tbody','thead','hr','del'],
    ALLOWED_ATTR:['href'],ALLOW_DATA_ATTR:false,ALLOW_ARIA_ATTR:false,RETURN_DOM:true
  })
  if(!root)return ''
  // Only make links from the search provider's citation set clickable.
  for(const link of root.querySelectorAll('a')){
    const url=sourceURL(link.getAttribute('href'))
    if(!url || !sources?.some(s=>s.url===url.href)){
      link.replaceWith(...link.childNodes)
      continue
    }
    link.href=url.href
    link.target='_blank'
    link.rel='noopener noreferrer'
  }
  return root.innerHTML
}
</script>
