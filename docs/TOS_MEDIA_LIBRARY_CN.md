# 图像与视频素材库选型

本页保留早期选型记录。实际实现与部署请看[私有素材存储与计费](MEDIA_STORAGE_CN.md)。用户侧文件上传与读取统一经过站内鉴权，早期考虑的浏览器直传方案已取消。

## 推荐取舍

优先沿用 Gavin2API 的 Vue 页面、Go 鉴权、已有用户与任务表。图像创作、视频创作和做同款共用一个素材选择器。独立库原型可参考 [Shotstash](https://github.com/Aldyernesto/shotstash)，它的项目、素材分区、横竖屏预览、分片续传、重复文件提示和代理视频很贴合创作场景。

| 方案 | 值得复用的部分 | 接入代价 |
| --- | --- | --- |
| [Shotstash](https://github.com/Aldyernesto/shotstash)，MIT | 自托管视频素材库、角色、检索、分享、转码任务 | 前端用 React，服务端用 Next.js 和 Prisma。若整体部署需要处理账号映射、授权和额外任务队列。其[默认存储实现](https://github.com/Aldyernesto/shotstash/blob/main/docs/storage.md)经应用转发媒体，上传后还会完整读取对象校验，需评估 TOS 跨网读流量 |
| [VueFinder](https://github.com/n1crack/vuefinder)，MIT，加 [Uppy](https://uppy.io/docs/aws-s3/) | 文件夹、预览、搜索和大文件上传，可嵌入现有 Vue 界面 | 素材元数据、用户归属、授权、与生成任务的引用关系由 Gavin2API 管理。Uppy 的 S3 组件只负责上传 |
| [Payload](https://github.com/payloadcms/payload)，核心 MIT | 带管理后台的媒体集合、权限和 [S3 适配器](https://payloadcms.com/docs/upload/storage-adapters) | 适合运营团队管理共享模板。需要额外维护 Next.js 后台和登录集成 |

## 用一个真实任务验证

1. 先用测试私有桶。若使用 S3 适配器，按[火山引擎兼容说明](https://docs.volcengine.com/docs/torch-object-storage/compatibility-with-the-amazon-s-3-protocol?lang=zh)选择对应地域的 S3 端点，采用 virtual-hosted 请求和 V4 签名，关闭 path-style。Go 服务也可用[火山 TOS SDK](https://github.com/volcengine/ve-tos-golang-sdk)直接签发[限时访问链接](https://docs.volcengine.com/docs/torch-object-storage/standard-presigned-url-go-sdk?lang=zh)。不要混用两种端点和签名。
2. 用户上传两张图、一段竖屏视频，测试中途断网后继续上传。浏览器只获取当前对象或分片的短时授权。用户身份、对象路径、大小、格式和配额在服务端检查。核对 CORS、ETag、分片完成和取消，配置未完成分片清理。[火山分片上传示例](https://docs.volcengine.com/docs/volcano-engine-beginners-experiment/tos-uses-pre-signed-url-for-multi-part-upload?lang=zh)
3. 素材表保存稳定 ID、归属、对象键、时长、尺寸、缩略图、预览版本和处理状态。列表加载缩略图，点击或悬停再取低码率版本，测试进度拖动和 Range 请求。私有原片与公开灵感案例分开授权和缓存。
4. 视频编辑器输入 `@图片1`、`@视频1` 时绑定素材 ID，做同款可逐槽替换。提交时按当前模型核对数量、类型、时长和参考用途。排队后才读取原片的渠道在实际提交前重新签名，覆盖其拉取窗口。保存可追踪的引用关系，禁止因签名到期重提已计费任务。
5. 用第二个普通用户测试越权枚举、预览、替换、删除、跨任务引用和分享撤销，验证只允许访问本人或明确授权的素材。原片被任务引用时需明确保留策略。记录实测的上传耗时、首帧、回源字节、转码与存储用量后再决定是否整体移植。
