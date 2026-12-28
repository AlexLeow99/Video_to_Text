# 视频互动、发布与高级弹幕

## 数据与行为

- **点赞 / 点踩**：登录用户每个视频最多一个评价，可以点赞、取消、改成点踩或再次取消；游客可看到统计但不能投票。`video_reactions` 以 `(filename, username)` 为主键，`POST /api/videos/{filename}/reaction` 接收 `{"reaction":"like"|"dislike"|"none"}`，返回最新 `likes`、`dislikes`、`user_reaction`。页面显示好评率 `likes / (likes + dislikes)`；没有评价时显示“暂无评分”。
- **播放量**：`uploads.views` 在播放页实际打开时原子递增，播放页显示播放次数。
- **发布 / 下架**：上传记录新增 `published`（旧记录和新记录默认公开）。作者在管理页对已完成视频点“下架/发布”，游客索引、搜索、相关推荐、公开主页与视频接口只接受 `status='ready' AND published=1`。作者本人仍可打开自己的未发布/未完成视频预览。删除视频同时清理评价。

## 高级弹幕（可视化）

播放页右侧是**弹幕面板**，默认打开“弹幕列表”：显示时长、弹幕内容、类型（普通 / 高级 / BAS）与数量，点击条目可跳到对应播放时间。列表和高级设置共用同一个右侧面板：只有选择面板上的“高级弹幕”标签，或点击播放器工具条的“高级弹幕…”按钮，才会把列表切换为高级弹幕工作室。游客做这些操作时会先弹出当前页面的登录小窗；登录成功后不刷新页面，直接进入工作室，顶部导航、弹幕输入、点赞和评论表单也在原地切换为已登录状态，正在播放的视频不会中断。发送成功、点击“返回弹幕列表”、关闭按钮或 `Esc` 会恢复列表；新普通/高级/BAS 弹幕都会实时出现在列表里。

桌面端面板贴近播放器右侧并保持 sticky，面板高度动态**对齐视频高度**，下方再开始“接下来播放”列表；≤1000px 时面板跟随主栏堆叠到下方并恢复自然高度，选高级弹幕会自动滚到面板位置，页面不会横向溢出。高级编辑区只保留“可视化关键帧 / BAS 代码”子标签和关闭按钮，原先工作室的大标题和说明文字已移除。具体功能：

- 在 16:9 舞台里直接**拖动文字**；坐标以舞台宽高比例（0..1）保存，拖动值越小越靠左/上。
- 多个关键帧（2–12 个，默认起止两帧并把文字放在舞台中央）组成时间轴；每一帧可单独设置 `X / Y`、`Z 深度（×舞台宽度）`、`rotateX / rotateY / rotateZ`、`scale`、`opacity`、`color`。
- 全局设置：弹幕文字、字号（舞台宽度的百分比）、字体、粗体、阴影、描边宽度/颜色、持续时间（0.2–60s）、缓动（linear / easeIn / easeOut / easeInOut）。
- **预览与视频播放同步**：点击“预览动画”会定位到当前设定的弹幕时间并开始播放视频，同时在 `#dmPreviewLayer` 创建临时 `.dm-preview-live`（不写入弹幕表），用真实视频宽高按归一化比例渲染；编辑器小舞台跟随同一时间点。动画相位完全由 `video.currentTime - 弹幕时间` 计算：**暂停视频（原生控件或 `pause()`）立即冻结两处预览，继续播放才从同一相位继续**；拖回弹幕时间之前预览隐藏，超过持续时间后停在末帧，方便检查。其它正在显示的视频弹幕会暂时变淡，停止预览会暂停视频并移除临时元素。保存结构包含在 `danmaku.effect`（白名单校验后的 JSON 字符串）。
- **毫秒级弹幕时间定位**：工作室底部提供 `弹幕时间` 输入框（`MM:SS.mmm`，例如 `00:01.250`，也可直接输入秒数 `1.25`），进入工作室时默认取暂停时的播放头并四舍五入到毫秒；修改后会把视频精确定位到该时间并暂停（超出视频时长会报错且不移动），`当前时间` 按钮可把当前播放头（含毫秒）写回输入框。发送高级/BAS 弹幕时使用输入框中的时间（而不是再次读取播放头），所以暂停、预览之后的发送仍精确落在设定时间点；右侧弹幕列表的时间也显示到毫秒，点击即可跳到该精确时间。
- **响应式是核心约束**：所有位置只存归一化比例，不存像素。渲染时用当前弹幕层宽高换算 `left/top/fontSize/strokeWidth`，Z 平移 = `z × 当前宽度`；旋转/缩放以归一化锚点为中心。`ResizeObserver` 监听弹幕层，窗口缩放、横竖屏切换、全屏或不同设备宽度变化时按同一时间点重建，所以元素不会因为分辨率改变而丢失或偏到另一个相对位置。

## 工具栏与互动图标

播放器工具条的“弹幕开关、高级弹幕、弹幕颜色、自定义颜色、模式、字号、发送”均为固定尺寸的 SVG 图标按钮；点赞/点踩按钮为 SVG 图标加数字，不再显示随语言变化的文本。每个控件用 `aria-label` 和 `data-tooltip` 同时提供本地化功能文字；桌面只在指针悬停约 0.6 秒后才显示统一样式的提示条，**移开指针立即消失，点击后也不会因为按钮仍保留焦点而让提示常驻**（触屏/读屏使用 aria-label）。模式、字号图标随选择切换（滚动/顶部/底部、A 小/中/大），颜色以 SVG 色点表示，自定义颜色使用调色板 SVG 图标加透明原生取色器。

## 登录小窗与原地状态切换

所有页面共用 `templates/layout.html` 中的 `#loginModal`（`role="dialog"` / `aria-modal`，支持焦点陷阱、Esc、点击遮罩关闭和错误提示）。游客点击顶部“登录”、评论提示里的登录按钮，或触发点赞/踩、高级弹幕时都会打开它；登录请求以 `Accept: application/json` 提交到 `POST /login`，成功后返回用户名和头像 URL。前端更新 `window.CURRENT_USER`、隐藏 `#navGuest` 并显示 `#navUser`，派发 `auth:login` 事件，播放页据此启用弹幕输入/发送按钮、重建评论列表（含可删除按钮）并刷新当前用户的赞踩状态，同时**不移动、不替换 `<video>`，也不重新加载页面**。直接访问 `/login` 或普通表单登录仍保持原有的服务端重定向流程。

## BAS 文本弹幕

实现了零依赖、不执行代码的 BAS 文本对象子集，参考官方资料：

- [bilibili/bas 官方仓库](https://github.com/bilibili/bas) · [官方指南](https://bilibili.github.io/bas/#/guide) · [官方文档](https://bilibili.github.io/bas/#/docs)
- [BAS 弹幕基础教学（Bilibili 专栏）](https://www.bilibili.com/read/cv8276701/)

`parseBAS` 支持：

- `def text NAME { content = "..." fontSize = 6% x = 10% y = 50% anchorX = .5 anchorY = .5 color = 0x80D8FF bold = 1 ... }`
- `set NAME { x = 90% rotateZ = 360 ... } 6s`、`then set ...` 串联、连续顶层 `set` 并行、用 `{ set ... set ... }` 表示并行组。
- 可在 BAS 标签页点击“导入 .bas 文件”读取本地 `.bas` / `.txt`（UTF-8，≤32 KB）脚本；也支持直接粘贴，导入后自动校验。
- 可动画属性：`x y alpha color scale rotateX rotateY rotateZ`；`content` / `fontSize` 可在 `set` 中切换（在段结束时生效）；`duration` 覆盖生命周期。
- 时间 `500ms`、`1.5s`、`1m30s`、`20.5s500ms`；颜色 `0xRRGGBB`；常见 easing 别名（`ease-in`、`easeOut` 等）。
- **归一化**：百分比坐标/字号本来就跟舞台比例；官方允许的绝对数字（例如 `x=640`、`fontSize=25`）按 1280×720 设计基准转换成比例，再随容器缩放。BAS 没有 Z 位移轴时 `z=0`，需要 Z 轴移动请用可视化关键帧。
- 该子集**不执行** `path`、`button`、`parent` 嵌套、`let` 模板；遇到这些/不安全字体/未知语法会给出可读错误。未知 easing 回退为 linear 并给警告；在管理端明确提示支持的是 BAS **文本**对象。
- 安全性：自写词法/语法解析器、纯数据、无 `eval`/`Function`/`innerHTML`/CSS 字符串拼接；`textContent` 写入内容，字体名白名单，严格对象名/长度/数值/嵌套/时长限制。参考官方历史 XSS/CSS 注入问题，不信任脚本里的任何“样式字符串”。

脚本以原文存入 `danmaku.bas`，`POST /api/danmaku/{filename}` 现在接受三种 `kind`：

| kind | 字段 | 说明 |
| --- | --- | --- |
| `normal`（或省略） | `content color mode size time` | 原普通弹幕，兼容旧客户端 |
| `advanced` | `effect`（完整关键帧 JSON）、`time` | 可视化工作室产生的归一化动画 |
| `bas` | `bas`（原文）、`time` | 服务端先做结构/长度/文本对象校验，浏览器端再解析渲染 |

## 代码结构与验证

- 纯计算：`static/danmaku-fx.js`（浏览器 `window.DanmakuFX`，Node `require`），单测 `tests/danmaku-fx.test.cjs`。
- 右侧面板、弹幕列表、编辑器：`static/danmaku-studio.js`；播放器集成与响应式渲染：`templates/player.html`（内联引擎 + `DanmakuRenderer.applyState`）。
- 服务端：`internal/web/danmaku.go`（白名单校验/DTO）、`internal/web/engagement.go`、`internal/store/engagement.go`、`internal/store/store.go`、`internal/i18n/i18n.go`。
- 测试：`go test ./...`、`go vet ./...`、`node --test tests/danmaku-fx.test.cjs`（11 个内核测试组），以及隔离沙箱的浏览器端到端测试（赞踩/播放量/发布、拖拽关键帧、XYZ 旋转、BAS 发送/回放、320–1440px 多宽度位置保持验证）。
