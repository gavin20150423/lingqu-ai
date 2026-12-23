import {guidedShot, imageShot, textShot, type PublishedExample} from './publishedTypes'

// Matching JSON and animated WebP linked by the example README. Use the
// actual animated clip length as frame delays can differ from nominal FPS.
// Only link input files explicitly published by the author, not local paths
// such as mountains.png, sunset.png and ComfyUI_256804_.png in the workflow.
export const examplesRevision='f9431bb000ce792094ff345446e22cac1ea6cef3'
const repoName='comfyanonymous/ComfyUI_examples'
const blob='https://github.com/'+repoName+'/blob/'+examplesRevision+'/'
const raw='https://raw.githubusercontent.com/'+repoName+'/'+examplesRevision+'/'
const entries=[
  {
    file:'wan22/text_to_video_wan22_14B', title:'霓虹夜奔', model:'Wan 2.2 14B', category:'文生视频',
    outputInfo:{width:1280,height:704,seconds:3.534}, inputs:[],
    remix:textShot('夜色中的机器人沿未来都市街道疾跑。用低机位侧跟拍保持主体清晰，霓虹招牌和冷暖反光从两侧掠过，暗处保留细节。')
  },
  {
    file:'wan22/text_to_video_wan22_5B', title:'火山上的狐狸', model:'Wan 2.2 5B', category:'文生视频',
    outputInfo:{width:1280,height:704,seconds:1.681}, inputs:[],
    remix:textShot('无人机视角掠过火山口，一只狐狸沿火山斜坡前行。远处岩浆喷发，火光透过烟雾映在毛发上，镜头平稳向前飞行。')
  },
  {
    file:'wan22/image_to_video_wan22_14B', title:'花间疾行', model:'Wan 2.2 14B', category:'图生视频',
    outputInfo:{width:768,height:768,seconds:5.022}, inputs:["chroma/fennec_girl_flowers.png"],
    remix:imageShot('角色首帧','首帧中的角色迅速俯身，拾起道具后转向前方加速移动，头发和衣角随之摆动。动作紧凑连贯，保留服饰和环境的原始细节。')
  },
  {
    file:'wan22/image_to_video_wan22_5B', title:'原野漫步', model:'Wan 2.2 5B', category:'图生视频',
    outputInfo:{width:1280,height:704,seconds:1.681}, inputs:["chroma/fennec_girl_hug.png"],
    remix:imageShot('角色首帧','保留首帧中的角色和郊外风景。角色向前迈步，微风拨动花草，镜头保持步伐一致，背景自然向后移动。')
  },
  {
    file:'wan/text_to_video_wan', title:'雪林追踪', model:'Wan 2.1', category:'文生视频',
    outputInfo:{width:832,height:480,seconds:2.046}, inputs:[],
    remix:textShot('白天的雪林，远处群山覆雪，一只赤狐在树影之间迅速穿行。低机位跟拍，积雪随脚步轻轻飞溅。')
  },
  {
    file:'wan/image_to_video_wan_example', title:'角色回身', model:'Wan 2.1', category:'图生视频',
    outputInfo:{width:512,height:512,seconds:2.046}, inputs:["flux/flux_dev_example.png"],
    remix:imageShot('人物首帧','让画面中的角色转身望向身后，视线先动，肩膀和头发随后轻摆。保持面部特征和原画风格，周围环境稳定。')
  },
  {
    file:'wan/camera_image_to_video_wan_example', title:'拉远运镜', model:'Wan 2.1 Camera', category:'图生视频',
    outputInfo:{width:512,height:512,seconds:5.022}, inputs:["flux/flux_dev_example.png"],
    remix:imageShot('人物近景','保持角色在画面中央，从近景匀速拉远到全身和周围环境。角色可轻微呼吸，保持发型衣饰和光线一致。')
  },
  {
    file:'wan/vace_reference_to_video', title:'舞台上的转身', model:'Wan 2.1 VACE', category:'角色动画',
    outputInfo:{width:768,height:768,seconds:5.022}, inputs:["chroma/fennec_girl_sing.png"],
    remix:guidedShot(['角色参考图'],'保留参考图人物的面部和服饰设计，安排角色在舞台上边唱边跳，顺着舞步转身并面向观众，灯光随动作变化。')
  },
  {
    file:'ltxv/ltxv_image_to_video.0.9.5', title:'雪原里的赤狐', model:'LTXV 0.9.5', category:'图生视频',
    outputInfo:{width:768,height:512,seconds:3.977}, inputs:["ltxv/fox.jpg"],
    remix:imageShot('雪景首帧','主体轻盈地穿过雪地，脚下新雪微微飞溅，呼出的白雾在冬日空气中散开。镜头贴近主体缓慢跟随，保留皮毛和环境的细节。')
  },
  {
    file:'ltxv/ltxv_image_to_video_simple.0.9.5', title:'雪地足印', model:'LTXV 0.9.5', category:'图生视频',
    outputInfo:{width:768,height:512,seconds:3.977}, inputs:["ltxv/fox.jpg"],
    remix:imageShot('动物首帧','画面中的动物轻轻踏过新雪，呼气在冷空气中化成白雾，身后出现连续足印。保持主体毛色与自然环境稳定。')
  },
  {
    file:'ltxv/ltxv_text_to_video_0.9.5', title:'穿云见湖', model:'LTXV 0.9.5', category:'文生视频',
    outputInfo:{width:768,height:512,seconds:3.977}, inputs:[],
    remix:textShot('清晨航拍，镜头从云雾中升起，露出雪峰环抱的高山湖。无人机转为平飞，沿镜面般的水面向前，山脊的倒影缓缓展开。')
  },
  {
    file:'cosmos/text_to_video_cosmos_7B', title:'蓝银冰瀑', model:'Cosmos 7B', category:'文生视频',
    outputInfo:{width:1280,height:704,seconds:4.961}, inputs:[],
    remix:textShot('冬日瀑布部分结冰，半透明冰柱在阳光下折出蓝银色光斑。流动的水从冰层下涌出，落进半冻结的水潭，边缘碎冰轻晃。')
  },
  {
    file:'cosmos/image_to_video_cosmos_7B', title:'冬装角色微动', model:'Cosmos 7B', category:'图生视频',
    outputInfo:{width:1024,height:1024,seconds:4.961}, inputs:[],
    remix:imageShot('人物首帧','保留参考画面的角色、发色和服装纹样。人物轻轻转动视线，长发和围巾被风带起，光线在面部缓慢变化。')
  },
  {
    file:'cosmos_predict2/cosmos_predict2_2b_i2v_example', title:'山间延时穿越', model:'Cosmos Predict2 2B', category:'图生视频',
    outputInfo:{width:848,height:480,seconds:5.766}, inputs:[],
    remix:imageShot('山景首帧','快速向前穿越风景，利用延时摄影表现风吹动云雾、植被和光影。保持空间结构稳定，镜头连续顺滑。')
  },
  {
    file:'hunyuan_video/hunyuan_video_text_to_video', title:'雪山下的旅人', model:'HunyuanVideo', category:'文生视频',
    outputInfo:{width:848,height:480,seconds:2.993}, inputs:[],
    remix:textShot('日系动画风格，一位金发狐耳旅人穿着粉色毛衣和蓝色长裙，沿开阔山路行走。远处雪山清晰，长发和裙摆迎风摆动。')
  },
  {
    file:'hunyuan_video/hunyuan_video_image_to_video', title:'轻盈奔跑', model:'HunyuanVideo', category:'图生视频',
    outputInfo:{width:720,height:720,seconds:2.173}, inputs:["flux/flux_dev_example.png"],
    remix:imageShot('角色首帧','画面中的角色从静止进入小跑，动作轻盈自然，服装和头发随身体节奏起伏。镜头跟随主体，保持五官和画风一致。')
  },
  {
    file:'hunyuan_video/hunyuan_video_image_to_video_v2', title:'迎面走来', model:'HunyuanVideo I2V v2', category:'图生视频',
    outputInfo:{width:720,height:720,seconds:2.337}, inputs:["flux/flux_dev_example.png"],
    remix:imageShot('角色首帧','主体沿当前视线方向缓步走来，镜头轻微后退以维持构图。让手臂自然摆动，保留发型、服装细节和原始光影。')
  }
]
export const exampleWorkflows:PublishedExample[]=entries.map(({file,inputs,...item})=>{
  const [folder,stem]=file.split('/')
  const url=raw+file+'.webp'
  return {
    ...item,id:'example_'+folder+'_'+stem,original:stem,author:'comfyanonymous',
    mediaType:'animation',sourceKind:'examples',repoName,
    sourcePage:'https://comfyanonymous.github.io/ComfyUI_examples/'+folder+'/',
    preview:url,video:url,videoPage:blob+file+'.webp',json:blob+file+'.json',
    mirror:'https://cdn.jsdelivr.net/gh/'+repoName+'@'+examplesRevision+'/'+file+'.webp',
    inputs:inputs.map(path=>({name:path.split('/').pop()!,url:raw+path}))
  }
})
