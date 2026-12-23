import {frameShot, guidedShot, imageShot, textShot, type ComfyEntry} from './publishedTypes'

// Paired via io.outputs in the Comfy-Org index pinned by published.ts.
// Keep the two style transition inputs in chronological order.
export const extraComfy:ComfyEntry[]=[
  {
    id:'video_minimax_h3_i2v', author:'ComfyUI', original:"MiniMax H3: Image to Video",
    title:'透明科技产品光效', category:'商业广告', model:'MiniMax H3',
    outputInfo:{width:640,height:640,seconds:5.167},
    output:'video_minimax_h3_i2v.mp4', inputs:["transparent_rgb_gaming_mouse.png"],
    remix:imageShot('商品首帧','让商品保持原来的造型，置于黑色影棚中。蓝色与橙色轮廓光交替扫过表面，镜头平缓向侧面推进，定格在材质细节上。')
  },
  {
    id:'video_minimax_h3_r2v', author:'ComfyUI', original:"MiniMax H3: Reference to Video",
    title:'天台上的对决', category:'角色动画', model:'MiniMax H3',
    outputInfo:{width:864,height:480,seconds:2.333333},
    output:'video_minimax_h3_r2v.mp4', inputs:["red_superboy_on_city_roof.png","mecha_dragon_lightning.png"],
    remix:guidedShot(['主角参考图','对手参考图'],'主角站上城市天台，远处一道闪电照亮对手。镜头从俯视视角绕至主角肩后，显出双方的距离与对峙气势。红蓝对比的漫画光影，稳定保留两个角色的外观。')
  },
  {
    id:'video_ltx2_5_i2v', author:'ComfyUI', original:"LTX-2.5: Image to Video",
    title:'霓虹义体扫描', category:'角色动画', model:'LTX-2.5',
    outputInfo:{width:1280,height:704,seconds:5.041667},
    output:'video_ltx2_5_i2v.mp4', inputs:["neon_cyborg_portrait.png"],
    remix:imageShot('赛博角色首帧','让角色缓缓转头，镜头沿视线平滑摇向一旁。眼部光源逐渐亮起，一道扫描光掠过脸部，环境霓虹在皮肤和金属边缘上反射。')
  },
  {
    id:'api_grok_video', author:'ComfyUI', original:"Grok: Video generation",
    title:'机甲开舱', category:'角色动画', model:'Grok',
    outputInfo:{width:720,height:960,seconds:6.041667},
    output:'api_grok_video.mp4', inputs:["sci-fi_mech.png"],
    remix:imageShot('机甲首帧','固定机甲的外形，镜头缓慢推向头部。面甲沿精密机械关节分层展开，露出驾驶员的面孔，冷光照亮内部零件，保持暗色背景。')
  },
  {
    id:'api_kling4_i2v', author:'ComfyUI', original:"Kling 4.0: Image to Video",
    title:'时尚大片三连拍', category:'商业广告', model:'Kling 4.0',
    outputInfo:{width:724,height:1284,seconds:5.041667},
    output:'api_kling4_i2v.mp4', inputs:["kling4_editorial_portrait.png"],
    remix:imageShot('时尚人像首帧','以时尚杂志封面为基调，连拍三个节奏分明的镜头。先突出面部细节，人物用手轻推眼镜并望向镜头，快速拉远后以甩镜衔接最后一个造型。')
  },
  {
    id:'api_minimax_h3_max_turbo_i2v', author:'ComfyUI', original:"MiniMax H3 Max Turbo: Image to Video",
    title:'海岸弧线运镜', category:'商业广告', model:'MiniMax H3 Max Turbo',
    outputInfo:{width:1344,height:768,seconds:5.184},
    output:'api_minimax_h3_max_turbo_i2v.mp4', inputs:["teal_hypercar_seaside.png"],
    remix:imageShot('汽车首帧','保持汽车造型，镜头在海岸公路上沿车身走出平滑弧线，并逐步推向车头。海面反光在车漆上流过，收尾时稳定展示前脸。')
  },
  {
    id:'api_pixverse_v7_t2v', author:'ComfyUI', original:"PixVerse V7: Text to Video",
    title:'一镜入茶', category:'文生视频', model:'PixVerse V7',
    outputInfo:{width:1280,height:720,seconds:8.05},
    output:'api_pixverse_v7_t2v.mp4', inputs:[],
    remix:textShot('雨滴落在窗玻璃上，窗边木桌上有一只盛着热茶的青瓷杯。沿杯口微距推进，穿过升起的蒸汽，镜头潜入茶面倒影，连续过渡到另一片空间。')
  },
  {
    id:'api_pixverse_v7_i2v', author:'ComfyUI', original:"PixVerse V7: Image to Video",
    title:'星光薄纱音乐短片', category:'商业广告', model:'PixVerse V7',
    outputInfo:{width:720,height:1280,seconds:10.041667},
    output:'api_pixverse_v7_i2v.mp4', inputs:["pixverse_v7_i2v_input_image.png"],
    remix:imageShot('人物首帧','保持人像特征，用三段连续节拍拍摄时尚短片。薄纱在暗处微微飘起，珊瑚色霓虹映亮侧脸，星点高光沿衣料滑动，最后回到人物眼神。')
  },
  {
    id:'api_bfl_flux3_1_i2v', author:'ComfyUI', original:"FLUX 3.1 Video: Image to Video",
    title:'歌剧院的读者', category:'角色动画', model:'FLUX 3.1 Video',
    outputInfo:{width:960,height:960,seconds:5.041667},
    output:'api_bfl_flux3_1_i2v.mp4', inputs:["opera_box_dog_reader.png"],
    remix:imageShot('读者首帧','让画面里的读者缓缓合上手中小书，起身来到歌剧院包厢的黄铜栏杆边，低头望向观众席。暖色吊灯照亮背景，保持拟人角色造型。')
  },
  {
    id:'video_minimax_h3_t2v', author:'ComfyUI', original:"MiniMax H3: Text to Video",
    title:'暮色飞车', category:'文生视频', model:'MiniMax H3',
    outputInfo:{width:864,height:480,seconds:5.167},
    output:'video_minimax_h3_t2v.mp4', inputs:[],
    remix:textShot('雨后的未来城市，暮色正落在玻璃幕墙上。飞车从摩天楼之间飞驰而过，镜头跟随它掠过积水中的反光，再抬起展现城市天际线。宽银幕变形镜头、浅景深、细腻胶片颗粒。')
  },
  {
    id:'api_seedance2_5_i2v_1080p', author:'ComfyUI', original:"Seedance2.5 1080P: Image to Video",
    title:'双日与星环', category:'图生视频', model:'Seedance 2.5',
    outputInfo:{width:1280,height:720,seconds:5.056},
    output:'api_seedance2_5_i2v_1080p.mp4', inputs:["cosmoscape.png"],
    remix:imageShot('太空场景首帧','硬科幻长镜头。镜头从悬崖边的宇航员身后缓慢升起，远处巨大的星环和两轮太阳逐渐进入全景，尘埃轻轻漂浮。保持人物尺度和地貌稳定。')
  },
  {
    id:'api_seedance2_0_r2v', author:'ComfyUI', original:"Seedance 2.0: Reference to Video",
    title:'鱼眼自拍快切', category:'角色动画', model:'Seedance 2.0',
    outputInfo:{width:960,height:960,seconds:5.061995},
    output:'Seedance2.0_r2v_00006_.mp4', inputs:["selfie_cartoon_style.png"],
    remix:guidedShot(['人物参考图'],'用近距离鱼眼自拍视角展现参考人物。人物朝镜头靠近、转身并伸手互动，随节奏完成几个时尚造型切换。短促数字故障转场，保持人物身份和画风一致。')
  },
  {
    id:'video_ltx2_3_t2v', author:'ComfyUI', original:"LTX-2.3: Text to Video",
    title:'精密机械拼装', category:'文生视频', model:'LTX-2.3',
    outputInfo:{width:1280,height:704,seconds:5.041667},
    output:'video_ltx2_3_t2v.mp4', inputs:[],
    remix:textShot('摄影棚背景下，多组精密钛金属模块在空中旋转对齐，逐层吸合成完整机械装置。微距镜头跟随最后一块零件卡入凹槽，指示灯依次点亮，稳定展示组装成果。')
  },
  {
    id:'api_grok_reference_to_video', author:'ComfyUI', original:"Grok: Reference to Video",
    title:'手机里的奇遇', category:'角色动画', model:'Grok',
    outputInfo:{width:720,height:720,seconds:8.041667},
    output:'api_grok_reference_to_video.mp4', inputs:["quiet_girl.png","phone.png"],
    remix:guidedShot(['人物参考图','手机参考图'],'让参考人物和手机出现在同一场景里。手机从侧面转向镜头，屏幕亮起，人物好奇地靠近并与屏幕互动，光线自然照亮面孔。保持手机结构与人物细节。')
  },
  {
    id:'api_kling_v3_video', author:'ComfyUI', original:"Kling 3.0: Video Generation",
    title:'拳台出击', category:'图生视频', model:'Kling 3.0',
    outputInfo:{width:1764,height:1176,seconds:5.041667},
    output:'api_kling_v3_video.mp4', inputs:["boxing.png"],
    remix:imageShot('拳击运动员首帧','以低机位贴近拳台，镜头绕着运动员移动，捕捉蓄力和连续出拳的动作。拳套擦过镜头时带出速度感，汗珠在顶灯下闪过，面部和身体结构自然。')
  },
  {
    id:'api_seedance2_0_flf2v', author:'ComfyUI', original:"Seedance2.0: First-Last-Frame to Video",
    title:'环绕拉升回望', category:'首尾帧', model:'Seedance 2.0',
    outputInfo:{width:1280,height:720,seconds:7.059002},
    output:'api_seedance2_0_flf2v.mp4', inputs:["sd_first_frame.png","sd_last_frame.png"],
    remix:frameShot('人物背影首帧','正面全景尾帧','从人物背后起飞，沿平稳的半圆轨迹环绕约一百八十度，边转向人物正面边慢慢拉升。连贯过渡到尾帧的视角和景别，保持人物和场景一致。')
  },
  {
    id:'api_google_gemini_omni_flash_1_1_i2v', author:'ComfyUI', original:"Gemini Omni 1.1 Flash: Image to Video",
    title:'蓝调车影', category:'商业广告', model:'Gemini Omni 1.1 Flash',
    outputInfo:{width:1280,height:720,seconds:5.013},
    output:'api_google_gemini_omni_flash_1_1_i2v.mp4', inputs:["blue_studio_car.png"],
    remix:imageShot('汽车首帧','镜头沿汽车后视镜反射的光束滑动，蓝调影棚中的薄雾慢慢散开。拉远露出完整车身，让光带沿着车身线条移动，保留原车的造型和颜色。')
  },
  {
    id:'video_ltx2_i2v', author:'ComfyUI', original:"LTX-2: Image to Video",
    title:'复古餐厅回眸', category:'图生视频', model:'LTX-2',
    outputInfo:{width:1280,height:704,seconds:4.84},
    output:'video_ltx2_i2v.mp4', inputs:["freckled_curly_girl.png"],
    remix:imageShot('人像首帧','五十年代复古餐厅的电影近景。人物抬起头与镜头对视，随后自然微笑，暖色灯光在发梢形成柔和轮廓，背景轻微虚化。')
  },
  {
    id:'api_happyhorse1_0_i2v', author:'ComfyUI', original:"HappyHorse: Image to Video",
    title:'粉色花丛里的马', category:'图生视频', model:'HappyHorse 1.0',
    outputInfo:{width:1284,height:718,seconds:7.162667},
    output:'api_happyhorse1_0_i2v.mp4', inputs:["pink_city_horse.png"],
    remix:imageShot('动物首帧','沿主体缓慢环绕，微风吹动周围粉色植被和动物的毛发。动物慢慢转头看向镜头，保持动作柔和与身体比例自然。')
  },
  {
    id:'api_seedance2_0_t2v', author:'ComfyUI', original:"Seedance 2.0: Text to Video",
    title:'星云时装秀', category:'文生视频', model:'Seedance 2.0',
    outputInfo:{width:1280,height:720,seconds:5.061995},
    output:'api_seedance2_0_t2v.mp4', inputs:[],
    remix:textShot('星云映照的梦幻殿堂，高定时装模特从漂浮的纱幔之间走来。柔和的光线从肩后透过流动衣料，镜头向后平移并绕出小弧线，展现服装的层次与廓形。')
  },
  {
    id:'template_ltx2_3_style_transition', author:'shane', original:"LTX-2.3 Style Transition",
    title:'火焰风格转场', category:'首尾帧', model:'LTX-2.3',
    outputInfo:{width:704,height:1280,seconds:5.8},
    output:'template_ltx2_3_style_transition.mp4', inputs:["ltx23_flf2v_first_frame.png","ltx23_flf2v_last_frame.png"],
    remix:frameShot('原画风首帧','目标画风尾帧','让人物的动作在两张画面之间延续。一束火焰从手边升起并掠过镜头，随着火光散去自然切换至目标画风。保持人物五官和视线稳定。')
  },
  {
    id:'video_hunyuan_video_1.5_720p_t2v', author:'ComfyUI', original:"Hunyuan Video 1.5 Text to Video",
    title:'纸飞机穿城', category:'文生视频', model:'HunyuanVideo 1.5',
    outputInfo:{width:1280,height:720,seconds:5.041667},
    output:'video_hunyuan_video_1.5_720p_t2v.mp4', inputs:[],
    remix:textShot('跟随一架白色纸飞机在高楼之间穿行。第一人称追逐视角贴近机翼，纸飞机顺着气流转弯俯冲，越过楼顶后滑向开阔的天空。')
  },
  {
    id:'video_wan_vace_flf2v', author:'ComfyUI', original:"Wan2.1 VACE First-Last Frame",
    title:'花海起舞', category:'首尾帧', model:'Wan 2.1 VACE',
    outputInfo:{width:512,height:512,seconds:5.0625},
    output:'video_wan_vace_flf2v.mp4', inputs:["video_wan_vace_flf2v_start_image.png","video_wan_vace_flf2v_end_image.png"],
    remix:frameShot('起舞首帧','收势尾帧','让人物在半透明的花海中连贯起舞，衣摆和花瓣随转身轻盈飘动。镜头温和跟随舞步，最后自然收势，贴合尾帧姿态和构图。')
  },
  {
    id:'template_eric_exploded_view', author:'enigmatic_e', original:"Exploded View Animation",
    title:'商品爆炸分解与重组', category:'商业广告', model:'Nano Banana 2 · Seedance 2.0',
    outputInfo:{width:1280,height:720,seconds:8.083333},
    output:'template_eric_exploded_view.mp4', inputs:["template_eric_exploded_view_first_frame.png"],
    remix:imageShot('商品首帧','固定机位展示商品，外壳和内部零件沿各自装配轴有序分离，悬停成清晰的分解视图，短暂停顿后逐层精准归位，重新组合成首帧中的完整产品。')
  }
]
