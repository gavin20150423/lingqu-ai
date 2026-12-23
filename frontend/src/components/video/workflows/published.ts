import { extraComfy } from './publishedComfy'
import { exampleWorkflows } from './publishedExamples'
import { thinniWorkflows } from './publishedThinni'
import { frameShot, guidedShot, imageShot, pairedShot, textShot, type ComfyEntry, type PublishedExample } from './publishedTypes'
export type { PublishedExample, RemixRecipe, RemixSlot } from './publishedTypes'

// Each output comes from this template's io.outputs in the pinned upstream index.
// Keep the filename as published. Several outputs do not use the JSON stem.
export const revision='95f12929acee07b33f5a2fe67c2d1b810a836e2e'
const repository='Comfy-Org/workflow_templates'
const blob='https://github.com/'+repository+'/blob/'+revision+'/'
const raw='https://raw.githubusercontent.com/'+repository+'/'+revision+'/'
export const sourceIndex=blob+'templates/index.json'
// Width, height and duration read from each published MP4, not an intermediate node.
const entries:ComfyEntry[]=[
  {
    id:'templates_product_scene_transformation', author:'sirolim', original:"Product Scene Transformation",
    title:'商品场景变换', category:'商业广告', model:'Kling · Wan',
    remix:imageShot('商品首帧','保持商品主体、颜色、标识和位置稳定，镜头沿商品正面略微推进。以连续的光影过渡变换周围场景，保留材质质感和真实接触阴影。'),
    outputInfo:{width:1280,height:720,seconds:4.166667},
    output:'templates_product_scene_transformation_output.mp4', inputs:["comfy_sofa.png"]
  },
  {
    id:'video_ltx2_5_flf2v', author:'ComfyUI', original:"LTX-2.5: FLF2V",
    title:'机械手聚能', category:'首尾帧', model:'LTX-2.5',
    remix:frameShot('机械手首帧','聚能完成尾帧','让机械手的手指缓慢张开，微弱电流从指节沿着金属表面汇入掌心，逐步形成明亮的能量场。保持关节结构稳定，最终贴合尾帧的光效。'),
    outputInfo:{width:1280,height:704,seconds:5.041667},
    output:'video_ltx2_5_flf2v.mp4', inputs:["robot_hand.png","robot_hand_energy.png"]
  },
  {
    id:'video_ltx2_3_flf2v', author:'ComfyUI', original:"LTX-2.3: FLF2V",
    title:'经典汽车视角切换', category:'首尾帧', model:'LTX-2.3',
    remix:frameShot('汽车俯视首帧','低机位尾帧','从俯视汽车的角度向前平稳下降，沿车身弧线自然过渡到低机位特写。保持车身比例、车轮与灯光细节，最终停在尾帧构图。'),
    outputInfo:{width:1280,height:704,seconds:4.84},
    output:'video_ltx2_3_flf2v.mp4', inputs:["high_view_classic_car.png","low_view_classic_car.png"]
  },
  {
    id:'template_sirolim_image_script_video', author:'sirolim', original:"Image to Script to Kling Video Generation",
    title:'从单图到脚本再到成片', category:'商业广告', model:'Gemini · Kling O3',
    remix:imageShot('故事首帧','以首帧为开场，设计一段连贯的三镜短片。先交代环境和主体，再跟随主角的动作切换到近景，最后用有记忆点的细节收束。保持每个镜头的造型和光线一致。'),
    outputInfo:{width:720,height:1280,seconds:12.041995},
    output:'output_image_script_video.mp4', inputs:["input_storyboard_video.jpg"]
  },
  {
    id:'template_product_placement', author:'Julien | MJM', original:"Product Placement",
    title:'商品植入', category:'商业广告', model:'Gemini · Kling 3.0',
    remix:guidedShot(['商品正面','商品侧面','商品细节','场景参考图'],'参考前三张图片还原商品的准确外观，将商品自然放入最后一张图中的场景。镜头缓慢移向商品，匹配环境的光线方向、接触阴影和透视。'),
    outputInfo:{width:1440,height:1440,seconds:5.041667},
    output:'template_product_placement.mp4', inputs:["product_1_product_placement.png","product_2_product_placement.png","product_3_product_placement.png","reference_image_product_placement.png"]
  },
  {
    id:'templates_mjm_looped_restyler', author:'Julien | MJM', original:"Looped Restyler",
    title:'循环风格重绘', category:'循环动画', model:'Gemini · Wan 2.2',
    remix:imageShot('原画首帧','以参考构图为锚点，镜头小幅环绕主体，画面材质和绘画风格依次流畅变换。最后恢复起始视角、风格和光线，形成首尾连续的循环。'),
    outputInfo:{width:1024,height:1024,seconds:6.75},
    output:'templates_mjm_looped_restyler.mp4', inputs:["looped_restyler_init.png"]
  },
  {
    id:'template_purz_wan22_animate_auto_character_replace', author:'PurzBeats', original:"Wan2.2 Animate: Automatic Character Replacement",
    title:'动作保留与角色替换', category:'角色动画', model:'Wan 2.2 Animate',
    remix:pairedShot('video','替换角色','动作视频','用参考图中的角色替换视频里的表演者，逐拍跟随原视频的肢体动作、表情、视线和运镜。保持参考角色的五官与服饰稳定，保留原场景。'),
    outputInfo:{width:720,height:720,seconds:5.041667},
    output:'wan22-animate-auto-character_replace-output.mp4', inputs:["old_man_dancing.jpg","wan22-animate-auto-character_replace-input.mp4"]
  },
  {
    id:'template_sirolim_seamless_loop', author:'sirolim', original:"Video to Seamless Loop Converter",
    title:'视频无缝循环', category:'循环动画', model:'Wan 2.1 VACE',
    remix:pairedShot('video','循环起始画面','循环视频','以参考图作为循环衔接点，延续原视频的动作和镜头运动，在末尾平稳回到开头。让首尾帧的光线、主体姿态和运动方向连续。'),
    outputInfo:{width:448,height:704,seconds:10.375},
    output:'template_sirolim_seamless_loop.mp4', inputs:["seamless_loop_input.mp4"]
  },
  {
    id:'templates-wan2_1_infinitetalk_music', author:'hellorob', original:"Audio-Driven Character Lip Sync Video",
    title:'音频驱动口型', category:'声音驱动', model:'Wan 2.1 InfiniteTalk',
    remix:pairedShot('audio','演唱人物','音乐片段','让参考图中的人物跟随音乐演唱，口型与人声逐字同步，并随节拍轻微点头、自然呼吸。保持五官、服饰和取景稳定。'),
    outputInfo:{width:480,height:832,seconds:32.04},
    output:'templates-wan2_1_infinitetalk_music.mp4', inputs:["wan2_1_infinitetalk_audio.mp3","wan2_1_infinitetalk_first_frame.png"]
  },
  {
    id:'video_ltx2_3_ia2v', author:'ComfyUI', original:"LTX-2.3: Image Audio to Video",
    title:'图片与音频联合驱动', category:'声音驱动', model:'LTX-2.3',
    remix:pairedShot('audio','人物首帧','对白音频','让参考人物自然说出音频中的对白，嘴部动作与语速、停顿精确对应。随情绪变化添加细微表情和手势，保持原图背景与画风。'),
    outputInfo:{width:1280,height:704,seconds:8.708333},
    output:'video_ltx2_3_ia2v.mp4', inputs:["cactus_man.png","ltx_23_audio.mp3"]
  },
  {
    id:'video_ltx2_5_t2v', author:'ComfyUI', original:"LTX-2.5: Text to Video",
    title:'文本生成视频', category:'文生视频', model:'LTX-2.5',
    remix:textShot('冰冷的雪林里，一位旅人缓慢抬头，细小雪花从额前飘过。镜头靠近他的面孔，捕捉呼出的白雾和眼神变化。冷色调电影近景，背景虚化。'),
    outputInfo:{width:1344,height:768,seconds:5.041667},
    output:'video_ltx2_5_t2v.mp4', inputs:[]
  },
  {
    id:'video_wan2_2_14B_i2v', author:'ComfyUI', original:"Wan 2.2 14B Image to Video",
    title:'单图生成视频', category:'图生视频', model:'Wan 2.2 14B',
    remix:imageShot('角色首帧','以参考图为起点，让角色快速向前迈步并进入战斗姿态。镜头顺着动作小幅跟随，保留画面中的白龙细节、角色服饰和光影。'),
    outputInfo:{width:640,height:640,seconds:5.0625},
    output:'video_wan2_2_14B_i2v.mp4', inputs:["video_wan2_2_14B_i2v_input_image.jpg"]
  },
  {
    id:'video_wan_vace_14B_v2v', author:'ComfyUI', original:"Wan2.1 VACE Control Video",
    title:'参考画面与控制视频', category:'角色动画', model:'Wan 2.1 VACE',
    remix:pairedShot('video','主体参考图','控制视频','将参考图的主体外观与控制视频里的运动轨迹结合，逐步还原动作节奏和镜头变化。保持参考主体的身份与材质一致，不在运动中切换造型。'),
    outputInfo:{width:720,height:720,seconds:3.0625},
    output:'video_wan_vace_14B_v2v.mp4', inputs:["video_wan_vace_14B_v2v_reference_image.jpg","video_wan_vace_14B_v2v_reference_image_control_video.mp4"]
  }
]
const official:PublishedExample[]=[...entries,...extraComfy].map(({inputs,output,...item})=>({
  ...item, json:blob+'templates/'+item.id+'.json', video:raw+'output/'+output,
  repoName:repository,sourceKind:'comfy',sourcePage:sourceIndex,mediaType:'video',
  preview:raw+'templates/'+item.id+'-1.webp',
  mirror:'https://cdn.jsdelivr.net/gh/'+repository+'@'+revision+'/output/'+output,
  videoPage:blob+'output/'+output,
  inputs:inputs.map(name=>({name,url:raw+'input/'+encodeURIComponent(name)}))
}))
// Keep the first three featured films and show all sources near the top.
export const published:PublishedExample[]=[
  ...official.slice(0,3),thinniWorkflows[0],exampleWorkflows[0],
  ...official.slice(3),...thinniWorkflows.slice(1),...exampleWorkflows.slice(1)
]
export const featured=[published[1],published[0],published[2]]
export function exampleById(id:unknown){
  return published.find(item=>item.id===id)
}
