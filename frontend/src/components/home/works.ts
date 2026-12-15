export const works = [
  { id: 'tide', kind: ['幻想世界', 'Fantasy'], title: ['星海来客', 'The sky below'], line: ['云海漫过山脊，鲸群沿着星光洄游。', 'A whale follows the stars across a sea of clouds.'],
    prompt: ['星空下的巨鲸由无数蓝色星点组成，掠过薄暮中的山谷。悬崖上站着一个渺小的旅人，云海尽头透出金色余晖。', 'A vast whale of blue starlight glides over a valley at dusk. A lone traveler stands on a cliff above a sea of clouds glowing gold.'] },
  { id: 'sun', kind: ['速度与光', 'Automotive'], title: ['落日追逐', 'Solar drift'], line: ['一脚油门，穿过最后一束日光。', 'One last run through the dying light.'],
    prompt: ['橙色超跑在火星荒原甩尾，低机位从车尾追拍。轮胎卷起赤红尘土，巨大的落日贴着峡谷边缘。', 'Track an orange supercar from a low rear angle as it drifts across a Martian desert. Red dust rises beneath a vast setting sun.'] },
  { id: 'crane', kind: ['纸艺与光影', 'Paper sculpture'], title: ['纸上鹤影', 'Wings of paper'], line: ['山海折入一张纸，金箔落在翼尖。', 'Folded waves and wings edged in gold.'],
    prompt: ['用层层剪纸构成山峦和深蓝海浪，白鹤展翅飞过朱红圆日。枫叶散落，金箔勾出翼尖和浪花。', 'Layer cut paper into mountains and indigo waves. A white crane crosses a vermilion sun, its wings and the foam edged with gold leaf.'] },
  { id: 'bloom', kind: ['未来人像', 'Fashion portrait'], title: ['琉璃花园', 'Glass garden'], line: ['花瓣折射虹彩，在耳畔悄然盛开。', 'Glass petals catch a spectrum of light.'],
    prompt: ['银发模特闭眼仰起脸庞，透明花瓣在耳畔绽放。淡紫色背景，柔和侧光透过琉璃，折射出细碎虹彩。', 'A silver-haired model lifts her face, eyes closed. Translucent flowers bloom by her ear, scattering soft iridescent light against lilac.'] },
  { id: 'spire', kind: ['科幻短章', 'Science fiction'], title: ['寂静信号', 'Silent signal'], line: ['群山之间，一道红光唤醒了镜湖。', 'A single red signal wakes a frozen lake.'],
    prompt: ['冷灰色雪山倒映在静止的湖面上，黑色巨碑中央亮起一道红光。穿红斗篷的人独自站在冰面，正中构图。', 'A still lake mirrors gray mountains. A red seam glows in a black monolith above a lone figure in a red cloak. Symmetrical framing.'] },
] as const

export function artwork(index: number) {
  return '/brand/home/' + works[index].id + '.webp'
}
