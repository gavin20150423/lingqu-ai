# 灵感中心媒体文件

公开示例保存在 R2 的 `lingqu-gallery` 存储桶，域名为 `media.gavinteam.online`。对象键使用 `assets/films/<带内容摘要的文件名>.mp4`。此桶可公开访问，只放允许公开的示例。用户上传、历史任务、草稿与私有作品走各自的存储逻辑。

## 切换播放来源

本地 studio 模式访问 `/videos` 使用同站资源。访问 `/videos?media=cdn` 可以测试真实的媒体域名。若 CDN 首帧超过 1.8 秒或请求失败，播放器会尝试同站资源。只有主动打开的播放器会继续尝试外站原始文件。

正式构建时可设置环境变量 `VITE_GALLERY_MEDIA_ORIGIN=https://media.gavinteam.online`，Docker 构建可传入同名的 `--build-arg`。留空时视频使用同站资源，`https://cdn.gavinteam.online` 的公开图片默认走媒体域名。构建不依赖 R2 凭据或在线下载。

## 更新公开图片

新图片按内容摘要命名。将首页或分镜的公开 WebP 放进 `public/brand/home` 或 `public/brand/film`，视频封面按作品清单生成。其他品牌图片在 `tools/gallery-images.cjs` 中单独登记。运行以下命令生成上传目录与 `src/assets/galleryImages.json`。

```sh
node tools/gallery-images.cjs
```

只上传 `.cache/r2-pictures/assets/images` 中与清单匹配的新增文件到 `assets/images/`，保留子目录。上线前按实际来源验证每张图的内容摘要和跨域响应。若启用新站点，需给 R2 添加对应的只读来源，确保 WebGL 贴图和线稿对比可用。

```sh
node tools/gallery-images.cjs --verify
node tools/gallery-images.cjs --verify http://127.0.0.1:5188
```

打开 `/home?media=cdn` 和 `/videos?media=cdn` 在本地检查。普通本地地址依然使用同站资源。

## 更新公开作品

在前端目录运行下列维护命令。可在前三条命令后追加作品 ID 指定更新范围。源文件放在忽略的 `.cache/gallery` 目录中。需要 curl、带 libx264 的 FFmpeg、sharp 和 Playwright。可以用 `FFMPEG_PATH` 指定 FFmpeg 路径。

```sh
node tools/gallery-sources.cjs
node tools/encode-gallery.cjs
node tools/cache-video-posters.cjs
node tools/verify-gallery.cjs
```

发布前按 `src/components/video/workflows/filmAssets.json` 核对文件。若刷新后本地媒体目录中仍有未引用的旧版本，先将这些文件移出待上传目录。保留 R2 上仍被旧版页面使用的文件，以便回滚。上传时保持 `public/assets/films/` 下的相对路径，桶内从 `assets/films/` 开始。只上传清单中的 MP4，后台每批最多选择 100 个文件。

用下面的命令验证所有文件的分段读取、总长度和首段内容。随机打开几个文件测试拖动进度条和音频，检查重复请求是否命中边缘缓存。

```sh
node tools/verify-gallery.cjs https://media.gavinteam.online
```
