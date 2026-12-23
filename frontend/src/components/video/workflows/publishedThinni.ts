import {imageShot,type PublishedExample} from './publishedTypes'

// The author's README associates all six clips with one workflow. Neither
// original input images nor poster files are included in this repository.
export const thinniRevision='909e250f110cfc4098edc9038da86cb2ba85ee61'
const repoName='Thinni63/comfyui-workflows'
const folder='minimax-h3-i2v-auto/'
const blob='https://github.com/'+repoName+'/blob/'+thinniRevision+'/'+folder
const raw='https://raw.githubusercontent.com/'+repoName+'/'+thinniRevision+'/'+folder
const entries=[
  ['cherry','逆光落樱','逆光穿过花枝，花瓣在微风中轻轻飘落。镜头沿画面中的小径平稳推进，保留原图的空间层次，让前景花瓣偶尔掠过镜头。'],
  ['desert','风起沙丘','让夕阳的暖光掠过沙丘棱线，细沙随风贴地向前流动。镜头沿沙丘平缓横移，保留原有地貌和远处地平线。'],
  ['firefly','萤火之森','保持林间暮色和原始构图。点点萤火在树木间忽明忽暗，近处的光点缓缓升起，镜头轻轻推入林中。'],
  ['lake','晨雾湖光','薄雾沿湖面缓慢移动，阳光落在细碎涟漪上。固定远景的山林轮廓，只让雾气、光线和水面产生自然变化。'],
  ['snow','雪落松林','让雪花在松林间轻缓飘落，阳光透过针叶形成柔和光束。保留枝头积雪和原图的冷暖对比，镜头徐徐前移。'],
  ['lighthouse','风暴中的灯塔','海浪拍向岸边，远处的闪电短暂照亮云层。保持灯塔的位置和结构，让灯光穿过水汽缓慢扫过海面。']
]
export const thinniWorkflows:PublishedExample[]=entries.map(([slug,title,prompt])=>{
  const file=slug+'_mute.mp4'
  const path='examples/'+file
  return {
    id:'thinni_minimax_h3_'+slug,title,original:file,author:'Thinni63',
    mediaType:'video',sourceKind:'thinni',repoName,category:'图生视频',model:'MiniMax H3',
    outputInfo:{width:1280,height:704,seconds:10.125},
    sourcePage:'https://github.com/'+repoName+'/tree/'+thinniRevision+'/'+folder.slice(0,-1),
    preview:'',video:raw+path,videoPage:blob+path,json:blob+'workflow.json',
    mirror:'https://cdn.jsdelivr.net/gh/'+repoName+'@'+thinniRevision+'/'+folder+path,
    inputs:[],remix:imageShot('风景首帧',prompt)
  }
})
