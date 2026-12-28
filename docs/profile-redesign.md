# 个人中心重做记录

## 语言与性能选择

**结论：Go 后端 + 原生 JavaScript/Canvas 前端，不整体换语言，也不引入框架或外部 CDN。**

仓库已有的同机对照基准（[benchmarks/README.md](../benchmarks/README.md)，同一 SQLite schema、同一负载生成器、64 并发）显示：

| 服务 | 吞吐 | 空闲/忙碌 RSS | 运行时分发 |
| --- | ---: | ---: | --- |
| Python + Flask | 299 req/s | 39.0 / 41.3 MB | Python + 依赖 |
| Node 24 | 8,776 req/s | 49.9 / 82.4 MB | 89.6 MB runtime |
| Go（本项目实际配置） | 6,569 req/s | 12.8 / 27.9 MB | 19.2 MB 单 exe |
| Bun | 11,640 req/s | 17.8 / 34.3 MB | 155 MB runtime |

Bun 的纯 HTTP 吞吐最高，但个人中心不是高 QPS 页面：请求主要是一次模板渲染、几次 SQLite 查询，最重操作只是偶尔的头像解码。为它重写整个认证、迁移、任务管线和所有路由，还要多带一个 155 MB 运行时，整体效率反而下降。Python 的旧 Flask 行约慢一个数量级，没有必要退回。Go 的 12.8 MB 空闲内存、单二进制、现成路由/会话/SQLite 和原生并发图片处理最符合整套应用的总体成本。

前端只做展示、表单反馈和本地 Canvas 裁剪/缩放（预览和 512×512 PNG 导出），计算量小，原生 JS 足够；同时彻底移除了旧版的 `unpkg` Cropper.js 依赖（该 CDN 当前版本已与旧 API 不兼容，断网或版本漂移都会使上传必败）。

## 实现概览

- 页面：[templates/profile.html](../templates/profile.html)、[static/profile.js](../static/profile.js)、[static/style.css](../static/style.css)
- 页面与 JSON API：[internal/web/profile.go](../internal/web/profile.go)、[internal/web/avatar.go](../internal/web/avatar.go)
- SQLite 聚合/迁移：[internal/store/profile.go](../internal/store/profile.go)、[internal/store/store.go](../internal/store/store.go)
- 自动化测试：[internal/web/avatar_test.go](../internal/web/avatar_test.go)、[internal/store/profile_test.go](../internal/store/profile_test.go)

### 功能

- 头像：点击头像/按钮选图，或把图片拖到个人资料头部；本地 Canvas 圆形预览，拖动定位、滑块缩放（1×–3×）、重置、取消；支持键盘方向键微调、Esc 关闭、Tab 焦点约束与移动端触控。
- 个人资料：显示名称（40 字符，留空回退用户名）、私人邮箱（254 字节校验，仅本人页面可见）、多行个人简介（180 字符），服务端校验并持久化。
- 密码安全：当前密码验证、新密码至少 8 字符/最多 128 字符、确认一致、新旧不同；修改后旧密码不能登录，新密码可登录，当前会话保留。
- 内容概览：视频数（已完成/处理中/失败）、视频总时长、有效评论数、弹幕数；最近 4 条作品及状态徽标、缩略图、快捷入口。
- 页面适配中英文、深浅主题、自定义主题色；窄屏下页头换行、面板等宽、双列统计、弹窗适配视口。

### 头像管线

1. 浏览器先检查文件大小（≤20 MB）、类型并完整解码；任一失败给出可读错误，不改变旧头像。
2. Canvas 预览与输出共用同一裁剪模型，导出 512×512 PNG。
3. 浏览器用 `multipart/form-data` 上传到 `POST /api/profile/avatar`；服务端限制请求体和文件大小，完整解码（PNG/JPEG/GIF/WebP）并验证像素上限，拒绝伪造扩展名/损坏内容。
4. Go 居中裁剪、缩放（输入已是 512×512 时跳过高成本重采样）并重新编码为纯 PNG，去除元数据；写入同目录临时文件后原子替换。失败时旧文件保持不变。
5. 文件按不可变用户 ID 命名（`static/user/@u<id>.png`），避免 `Alice`/`alice` 在 Windows 上共用文件名。旧 `username.png` 仍可读取，账号首次上传时归档到隐藏文件；移除头像也只归档不删除。
6. 头像响应 `Cache-Control: no-store` + `X-Content-Type-Options: nosniff`；成功后前端用带版本参数的 URL 同时刷新资料页与顶栏头像。

### API（均需登录）

| Method | Path | 说明 |
| --- | --- | --- |
| `GET` | `/profile` | 个人中心页面 |
| `POST` | `/api/profile` | 更新 `display_name`、`email`、`bio`（JSON） |
| `POST` | `/api/profile/avatar` | 上传头像（multipart 字段 `avatar`） |
| `DELETE` | `/api/profile/avatar` | 归档当前头像并恢复默认首字母头像 |
| `POST` | `/api/profile/password` | 修改密码（JSON） |
| `GET` | `/avatar/{username}` | 自定义头像或生成的 SVG 默认头像 |
| `GET` | `/u/{username}` | 公开个人主页（访客可访问，只显示公开字段与 ready 作品） |
| `GET` | `/api/users/{username}/preview` | 公开资料预览 JSON（访客可访问，无邮箱/密码） |

JSON 写入要求 `application/json`、拒绝未知字段并限制请求体；写接口校验 Origin（浏览器跨站请求拒绝 403），配合 HttpOnly SameSite=Lax 会话 cookie。个人中心 API 会回查用户行，过期/不存在的会话只返回 401 JSON，不再出现“跳登录页 200 被前端当成成功”的假成功。

### 数据与兼容

- 只通过 `ALTER TABLE users ADD COLUMN` 追加 `display_name`、`bio`；旧行保留并默认空字符串。
- 追加 `uploads(username, id DESC)`、`comments(username)`、`danmaku(username)` 索引，个人统计使用 JOIN，孤儿评论/弹幕不计入。
- 不删除旧数据库或旧头像：升级路径经旧版本创建的真实 SQLite 数据验证，旧头像可读，首次上传/移除只移动为隐藏归档。
- 登录会话使用 `HttpOnly`、`SameSite=Lax` 的签名 `sess` Cookie，**滑动有效期 7 天**：每个动态页面/API 请求都会把 Cookie 重新签发为 `现在 + 7 天`，只有连续 7 天完全无活动后会话才过期，过期/伪造 Cookie 会被拒绝并清除。未配置 `SECRET_KEY`（或仍是旧公开回退值）时，首次启动用 `crypto/rand` 生成随机密钥并保存到 gitignored `.session-secret`，后续重启复用，旧公开密钥无法伪造会话；也可在 `.env` 配置固定 `SECRET_KEY` 覆盖。默认只监听 `127.0.0.1`。
- 静态资源路由只提供普通文件，禁止目录列表、点文件/隐藏归档和路径穿越。

## 验证

- `go test ./...`：头像校验/裁剪/重编码、原子替换/归档、大小写不同账号隔离、旧库迁移、统计口径、密码哈希更新、会话签名/7 天滑动续期/过期清理/持久密钥复用。
- 隔离沙箱（独立工作目录、临时 DB、独立端口、临时 `static`）端到端 20 组：未登录边界、旧默认密钥伪造拒绝、跨站 Origin 拒绝、资料保存/校验/XSS 转义、密码修改、离线裁剪拖动/缩放/重置、拖放、无效/超大文件、最终 512 PNG 校验、顶栏同步、移除归档、目录列表屏蔽、中英文与 390px 移动布局。
- 用上一提交的真实旧版程序创建账户与 `username.png` 头像，再用新程序在同库启动：列/索引迁移成功、记录无丢失、旧头像仍可显示；首次新上传写入 ID 文件并保留归档。

## 公开主页与资料预览

访客无需登录即可查看创作者资料，但采用明确的两步交互：

1. 点击视频卡片作者头像/用户名、播放页上传者、评论头像/名字或相关推荐作者时，在**触发头像右上方的锚定气泡** `#userPreview` 中展示公开资料，不再打开全屏遮罩或居中弹窗。气泡的**底边与头像底边对齐**（从头像底部向右上方展开）；优先放在头像右侧，空间不足时自动翻到左侧（同样底部对齐），极端窄屏再落到下方/上方；头像位置或视口变化时实时重算，不遮挡当前头像。点击评论里的用户名时也以该评论的头像作为锚点。
2. 气泡请求 `GET /api/users/{username}/preview`，只展示头像、显示名称、`@username`、简介、加入日期、公开作品数/总时长/评论数/弹幕数，以及“查看完整个人主页”按钮。气泡本身不导航；只有点击该按钮才进入 `/u/{username}`。支持 Esc、关闭按钮、点击外部关闭、关闭后焦点归还触发的头像/名字；非模态气泡打开时页面仍可滚动，Tab 移出气泡会自动收起；新发布的评论（前端动态创建）同样自动生效。

公开主页展示公开简介、加入日期、公开统计和所有 `ready` 作品。**邮箱、密码哈希、处理中/失败的上传及其评论/弹幕都不进入公开 DTO 或页面**；`PublicProfileStatsFor` 与 `PublicUploadsByUser` 在 SQL 层限定 `status='ready'`。本人登录后访问自己的公开主页会多一个“编辑我的资料”入口。
