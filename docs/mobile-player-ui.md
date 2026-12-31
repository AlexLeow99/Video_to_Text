# 手机端播放页 UI 契约（≤760px，未来 App 蓝本）

本文描述在线播放页 `/player/<filename>` 在手机宽度（`max-width: 760px`，以 iPhone SE 375×667 为第一目标、兼容 320×568）下的结构、状态、交互与稳定接口。桌面与平板（>760px）保持原有布局；离线缓存播放器（`/offline`）使用独立模板，不在这套手机版式内。

## 1. 布局（v28，Bilibili 式、视频优先）

```
.site-header                      手机紧凑头部；播放页内为 static（随页面滚走）
.player-wrap                      全宽视频 + 控制条 + 编辑舞台
                                  · 评论 / 高级：sticky top:0（固定播放）
                                  · 评论暂停或结束：视频隐藏
#watchMobileResumeBar             仅评论暂停/结束时出现：全宽「继续播放 / 重新播放」+ 时间条（sticky top:0）
#watchMobileNav                   全宽分类导航（40px，sticky）
  #watchMobileTabs                简介 | 评论 | 高级（文字 tab + 强调色下划线）
  #watchMobileDmEntry             「点我发弹幕」胶囊：任何 tab 都打开底部发弹幕面板
  #watchMobileDmTools             #danmakuToggle（弹幕总开关）
h1.watch-title                    以下 4 项仅「简介」显示
.publish-banner
.watch-engagement                 播放量 + 评级 + 四个扁平互动（赞 / 踩 / 收藏 / 缓存）
.uploader-row                     UP 主（由 JS 移到标题上方）+ 日期
#watchMobileOverviewPanel         简介 #summaryPanel、AI 问答 #askPanel
                                  #watchMobileRelatedSlot（推荐视频 #relatedVideos 移入）
#commentsSection                  评论区（独立，不带入简介）
#watchMobileDmPanel               #danmakuSide = 弹幕列表 + 高级弹幕工作室
#dmComposerBackdrop / #dmComposerSheet
                                  底部发弹幕面板；.danmaku-bar 由 JS 移入 #dmComposerBody
```

- 三个内容区同时只有一个是可见的；`hidden` 属性是最终状态。
- 进房默认 **简介**。标题、UP 主、发布提示和互动按钮只属于「简介」；在评论/高级中隐藏。
- 「简介」的阅读顺序：UP 主 → 标题 → 播放量/评级 → 四个扁平互动 → 简介 / AI 问答 / 推荐。
- 四个互动项不再使用大胶囊：`.reaction-group` 与 `.watch-library-actions` 以 `display:contents` 参与布局，赞 / 踩 / 收藏 / 缓存四等分一行、无边框无背景、图标在上、数字/文字在下。
- 桌面 DOM 不变：`watch-mobile-tabs.js` 只在 ≤760px 才移动节点；放大回桌面时恢复 `.danmaku-bar`、`#danmakuToggle`、`#danmakuSide`、`#relatedVideos`、UP 主行和评级胶囊的原始父节点、位置与 role。
- 评论、高级弹幕与空内容都按吸顶 chrome 高度设置最小高度，因此短列表也能把目标区准确放到视频/继续条 + 导航下方，导航真正吸住。
- 手机头部（所有页面）：图标化品牌（`.brand-name` 在 ≤760px 隐藏，仅保留 30–34px logo）+ 紧凑按钮，搜索独占第二行。≤340px 再缩小一档，保证英文游客头部在 320px 仍是一行。
- 首页/搜索（≤760px）：`.video-grid` 固定两列、无卡片外框、缩略图圆角 10；标题 13px、meta 11px（隐藏日期，保留收藏数），Watch later 30px。

### 吸顶关系与 CSS 变量

| 状态 | 导航位置 | 视频 / 继续条 | 目标滚动位置 |
| --- | --- | --- | --- |
| 简介 | `top: 0`，z-index 80 | `.site-header` static；视频不吸顶；滚走后允许小窗，小窗 `top` 不小于导航底边 + 8 | 上传者行顶部 = 导航底边 + 8px；小窗↩ 还原到页面顶部（头部 + 视频） |
| 评论·播放中 | `top: var(--watch-player-h)`，z-index 80 | `.player-wrap` sticky `top:0`，z-index 50；`.site-header` static | 评论区顶部 = 视频高 + 导航高 + 8px |
| 评论·暂停/结束 | `top: var(--watch-mobile-resume-h)`，z-index 80 | 视频 `display:none`；`#watchMobileResumeBar` sticky `top:0`，z-index 50，高 44 | 评论区顶部 = 44 + 导航高 + 8px |
| 高级 | `top: var(--watch-player-h)`，z-index 80 | `.player-wrap` sticky `top:0`，z-index 50 | 列表滚到导航下方；编辑时定位到 `#danmakuSide`，并保证文字输入框位于底部操作条上方 |
| 桌面 >760px | `#watchMobileNav` / `hidden` + `display:none` | 原布局 | 不滚动、不改 DOM |

JS 在 `<html>` 上实时写入：`--watch-player-h`、`--watch-mobile-tabs-h`、`--watch-mobile-resume-h`、`--watch-mobile-header-h`。`--watch-player-h` 在小窗激活时取 `#playerMiniSpacer` 的自然占位高度；评论暂停时隐藏视频仍保留上一次的自然高度；`--watch-mobile-resume-h` 实测继续播放条高度（回退 44px）。窗口/字体/登录状态/工作室变化由 `ResizeObserver` 或 `refresh()` 刷新。

## 2. 稳定选择器

未来 App 或深链脚本应优先使用下表的 ID / `data-*` 属性；不要依赖移动节点后的父子顺序。

| 元素 | 选择器 | 说明 |
| --- | --- | --- |
| 分类导航容器 | `#watchMobileNav` | 全宽 40px，sticky；`data-active-tab`；桌面 `hidden` |
| 三个 tab | `#watchTabOverview` / `#watchTabComments` / `#watchTabDanmaku` | 在 `#watchMobileTabs`（`role="tablist"`、`aria-label`）内；`role="tab"`、`aria-selected`、`aria-controls`、`tabindex` 0/-1；`data-watch-tab="overview\|comments\|danmaku"`；中文 `简介 / 评论 / 高级`，英文 `Info / Comments / Advanced` |
| 弹幕入口胶囊 | `#watchMobileDmEntry` | `.watch-mobile-dm-entry`；`aria-haspopup="dialog"`、`aria-controls="dmComposerSheet"`、`aria-expanded`；中文「点我发弹幕」，英文「Danmaku…」 |
| 弹幕开关 | `#danmakuToggle` | 由 JS 移入 `#watchMobileDmTools`；`aria-pressed`、`.is-off` |
| 继续播放条 | `#watchMobileResumeBar` | 仅评论暂停/结束时显示；`data-label-continue` / `data-label-replay`；文本 `#watchMobileResumeLabel`、时间 `#watchMobileResumeTime`；`aria-label` 含标签与时间。标签在 `video.ended` 或 `data-progress-state="finished"`（已看完的视频重开停在 0:00）时为「重新播放」，否则为「继续播放」 |
| 概览面板 | `#watchMobileOverviewPanel` | 仅手机 `role="tabpanel"`、`aria-labelledby="watchTabOverview"`；桌面 `display:contents` 透明参与布局 |
| 评论区 | `#commentsSection` | 仅手机 `role="tabpanel"`、`aria-labelledby="watchTabComments"`；桌面恢复无 role 的原样 |
| 高级面板 | `#watchMobileDmPanel` | 模板自带 `role="tabpanel"`、`aria-labelledby="watchTabDanmaku"`；`data-watch-panel="danmaku"` |
| 作者行 | `.watch-main .uploader-row` | 手机仅在简介显示；由 JS 移到标题上方 |
| 简介 / AI 问答 | `#summaryPanel` / `#askPanel` | 有条件渲染；随概览显示/隐藏 |
| 推荐视频 | `#relatedVideos` | 桌面在 `.watch-side`；手机移入 `#watchMobileRelatedSlot`（位于概览内） |
| 普通弹幕输入条 | `.danmaku-bar` | 手机被移入 `#dmComposerBody`；桌面回到播放器下方 |
| 底部发弹幕面板 | `#dmComposerSheet` / `#dmComposerBackdrop` | `role="dialog"`、`aria-modal="true"`、`aria-labelledby="dmComposerTitle"`、`tabindex="-1"`；内部 `#dmComposerTitle`、`#dmComposerClose`、`#dmComposerBody` |
| 面板内控件 | `#danmakuInput` / `#danmakuSend` / `#danmakuSettingsBtn` / `#danmakuColors` / `#dmCustomColorControl` / `.dm-bar-secondary` | 输入 38px/16px；发送 40×38；设置 36×38；色点 32px；自定义色 32px |
| 字号 / 位置分段 | `.dm-mobile-options`、`.dm-mobile-seg-btn[data-mobile-dm-size="s\|m\|l"]`、`[data-mobile-dm-mode="scroll\|top\|bottom"]` | `aria-pressed`、`.is-active`；驱动隐藏的 `#danmakuSize` / `#danmakuMode`（`change` 事件）；旧图标式模式/字号控件在手机面板内隐藏 |
| 弹幕侧栏 | `#danmakuSide` | 手机移入 `#watchMobileDmPanel`；包含列表与工作室 |
| 弹幕列表 | `#dmSideList` | 内层「弹幕列表」面板 |
| 工作室 | `#danmakuStudio` | 隐藏/显示仍由 `danmaku-studio.js` 的 `hidden` 决定 |
| 空概览提示 | `#watchMobileOverviewEmpty` | 无简介、无 AI 问答、无推荐视频时在概览内显示 |
| 编辑舞台 | `#dmStudioStage` / `#dmStudioItem` | 覆盖在视频上的编辑层；只有文字本体（含扩展触控区）可拖动 |

`body` 上的状态：

| 状态 | 含义 |
| --- | --- |
| `body.watch-mobile-tabs-ready` | 手机播放页控制器已接管（≤760px） |
| `body.watch-mobile-comments` | 当前是评论 tab；视频吸顶、小窗禁用 |
| `body.watch-mobile-comments-paused` | 评论 tab 且视频暂停/结束：视频隐藏、继续播放条显示、导航下移到 `--watch-mobile-resume-h` |
| `body.watch-mobile-dm` | 当前是高级 tab；视频吸顶、小窗禁用、切走时隐藏残留舞台 |
| `body.watch-mobile-dm-editing` | 高级 tab 且工作室打开；视频控制条、继续播放三角、编辑角标让位，整个视频成为舞台 |
| `body.dm-composer-open` | 底部发弹幕面板打开；`body` 禁止背景滚动，背景有遮罩 |
| `body[data-watch-tab]` | 当前 tab（`overview` / `comments` / `danmaku`）；仅手机存在 |
| `#watchMobileTabs[data-active-tab]`、`#watchMobileNav[data-active-tab]` | 同上，供样式/测试/宿主同步 |

## 3. JS API 与事件

```js
window.WatchMobileTabs = {
  version: 2,
  breakpoint: 760,
  tabs: ['overview', 'comments', 'danmaku'],
  isMobile(),                         // 当前是否已应用手机布局
  getActive(),                        // 'overview' | 'comments' | 'danmaku'
  activate(tab, { scroll: true, focus: false, source: 'api' }),
  reveal(),                           // 重新对齐当前 tab 的吸顶滚动位置
  refresh(),                          // 重新测量视频/导航/继续条高度
  openComposer(),                     // 打开底部发弹幕面板（游客也可打开，输入只读）
  closeComposer(),                    // 关闭（不自动归还焦点；UI 关闭按钮会归还）
  isComposerOpen(),                   // boolean
};
```

- `activate('comments', { scroll: true })` 适合 App 深链或“查看评论”按钮；`scroll:false` 只切状态。通过 API/键盘切换 tab 会先关闭已打开的发弹幕面板；用户直接点遮罩或关闭按钮关闭。
- 每次切换（以及初始进入手机布局、放大回桌面）在 `document` 上派发：

```js
document.addEventListener('watch:tabschange', e => {
  // e.detail = { tab, previous, mobile, source }
});
```

- 面板开关派发 `watch:composerchange`：`{ open: true|false }`。
- 普通弹幕发送成功后，播放器内联脚本派发 `danmaku:sent`（`detail.item` 为服务端返回的弹幕）；手机控制器据此收起面板并把焦点还给胶囊。桌面没有监听者。
- 键盘：←/→ 循环、Home/End 首尾；焦点跟随活动 tab（活动 tab `tabindex=0`，其余 `-1`）。面板打开时焦点进入输入框，Tab/Shift+Tab 在面板内循环；`Esc` 优先关闭打开中的设置/取色面板，其次关闭发弹幕面板。若发弹幕面板是在高级编辑器上叠加打开的，发送/关闭按钮/遮罩/`Esc` 都只关闭面板，工作室、编辑态和草稿保持打开（再按一次 `Esc` 才关闭工作室）；在游客登录小窗中按 `Esc` 只关闭小窗，焦点回到面板内的弹幕输入框。
- 小窗播放器：手机上**只在简介 tab** 可用；评论与高级期间 `window.VideoMiniPlayer.isActive()` 为 false（`player-mini.js` 的 `blocked()` 检查两个 body class 与工作室）。简介里滚到视频被吸顶导航盖住后才出现；位置夹取使用“头部底边或吸顶导航底边”作为最小 `top`，所以不会盖住分类/弹幕入口。点↩ 回到页面顶部（头部 + 完整视频）。
- 工作室打开时 `danmaku-studio.js` 不再自己滚动，而是调用 `WatchMobileTabs.reveal()`；`enterAdvanced` 中桌面/平板旧滚动逻辑保留。

## 4. 行为矩阵

| 操作 | 已登录 | 游客 |
| --- | --- | --- |
| 点「点我发弹幕」 | 底部面板弹出，输入框获得焦点；可排版并发送 | 面板同样弹出；输入只读、占位「登录后可发送弹幕」、发送禁用；点输入框弹出当前页登录小窗 |
| 登录成功后 | — | 面板保持打开，输入变可编辑、发送启用、焦点回到输入框；可继续发送或关闭 |
| 面板内选字号 / 位置 | 高亮分段按钮与 `aria-pressed` 更新，同时更新隐藏 `#danmakuSize` / `#danmakuMode`，发送载荷使用所选值 | 同左（登录后发送） |
| 选颜色 / 自定义色 | 预设色点或十六进制生效；自定义色按钮显示色块并标记 `.active` | 同左 |
| 打开弹幕设置 / 取色 | 在面板上方弹出底部面板（z 140），面板保持打开；改完关闭回到设置/取色按钮 | 同左 |
| 发送普通弹幕成功 | 新弹幕立即进入播放器与 `#dmSideListItems`，输入清空、面板收起、焦点回到胶囊；播放量不变 | — |
| 发送为空 / 未登录 | 不发送、不关闭 | — |
| 进「高级」 | 自动打开工作室（可视化关键帧、草稿初始化或保留） | 显示弹幕列表；无工作室 |
| 点内层「高级弹幕」 | 打开工作室 | 打开当前页登录小窗；登录成功后可继续进入 |
| 切到其他外层 tab | 若工作室打开：停止预览、关闭工作室、保留草稿；切回自动重新打开 | 无工作室可关 |
| 切走时正在发送 | `exitAdvanced` 拒绝关闭；`body:not(.watch-mobile-dm)` 强制隐藏舞台/预览，发送完成后再关闭并恢复列表 | — |
| 点内层「弹幕列表」 / 发送成功 | 工作室关闭；`WatchMobileTabs` 把“弹幕列表”滚回视频 + 导航下方 | — |
| 评论 tab：视频播放中 | 视频吸顶在顶部继续播放，导航贴在视频下沿，评论在其下 | 同左 |
| 评论 tab：暂停 / 结束 | 视频隐藏为「继续播放 / 重新播放」条 + 时间；点条即恢复播放（结束时或已看完重开从头）或暂停后继续；评论仍可发/回复 | 同左（游客登录后可发评论） |
| 评论 tab 回复/操作 | 小窗禁用；回复表单、取消/发送与评论菜单不被遮挡（播放中与暂停时都验证） | 同左 |
| 缩放窗口跨过 760px | 手机↔桌面节点、role、hidden、body class 全部恢复/重建；活动 tab 保留 | 同左 |

草稿（文字、字号、关键帧、BAS 源码等）保存在工作室 JS 状态中：外层 tab 切走再回来不会丢失；页面刷新才会重置。内置的“弹幕列表 / 高级弹幕”内层切换仍保留。

## 5. 触控与可读性规格（v28 紧凑）

| 区域 | 手机规格 |
| --- | --- |
| 头部（全部手机页面） | 图标化品牌（`.brand-name` 隐藏，logo 34px；≤340px 30px）；图标按钮 32px；语言 30px；登录/注册 30px / 12px；头像 30px；搜索独占第二行、高 32px、字号 16px；≤340px 控件再缩至 28px、头部 5px 边距 |
| 首页 / 搜索 | 固定两列；卡片无边框无背景；缩略图圆角 10；标题 13px、两行、min-height 36；meta 11px；作者头像 18；日期隐藏、收藏数保留；Watch later 30px、图标 14 |
| 分类导航 | 高 40px；tab 文字 12–13px、字重 600/700，活动项底部 18×3px 强调色下划线（不再是胶囊填充）；弹幕入口胶囊高 27–28px、图标 13–14、文字 11.5–12；弹幕开关 27–28px |
| 简介 | UP 主头像 26、名称 13；标题 17px / 1.4；播放量行 11.5px，评级胶囊改为同色文字；四个互动项各占 1/4、最小高 42、图标 20、数字/文字 11；简介/AI 面板 padding 12、圆角 12；推荐缩略图 112、标题 13；长英文/不可断词允许 `overflow-wrap:anywhere` |
| 继续播放条 | 全宽 44px，sticky `top:0`；强调色圆形播放图标 24；标签 13px/600；右侧时间 11.5px |
| 视频控制条 | 单行不换行（质量/倍速文字 `nowrap`）；音量滑杆隐藏；≤420px 隐藏画中画；≤360px 隐藏倍速；长时长（`2:34:56 / 2:34:56`）仍不溢出；≤340px 继续播放三角上移 14px |
| 底部发弹幕面板 | 底部圆角 16 的 bottom sheet，最大高 = 视口 − 键盘 inset − 12；`visualViewport` 键盘 inset 通过 `--dm-keyboard-inset` 抬升；标题 32/关闭 32；输入 38px / 16px；发送 40×38；设置 36×38；颜色行：标签 11px + 32px 色点（横向滑动）+ 32px 自定义色；字号/位置两行分段按钮高 30px、字号 11px 标签、12px 按钮；选项与输入间隔 8px |
| 编辑器 | 内层「弹幕列表/高级弹幕」高 40；「可视化/BAS」高 38；`−`/`+` 38×38；数字框 58×38 / 16px；文本/数字/下拉/颜色 40px / 16px；文本域最小高 84（最大 220，可拖高）；BAS 文本域 200；复选行 40 / 18px；关键帧按钮 38；时间输入 98×38 / 16px；底部 `预览动画`/`发送到弹幕` 44px 并平分；空状态行不占位；底部操作条 sticky 并带安全区 |
| 编辑器可见性 | 375×667：输入框在导航下方、底部操作条上方；320×568：拖拽提示在 `max-height:620px` 隐藏，使文字输入框完整可见 **同时** 内层列表/高级切换不被导航遮住（`scrollY≈78`） |
| 弹幕列表行 | 最小高 40；删除按钮 34；确认按钮 36；文本 12.5、时间 11.5 |
| 设置 / 取色面板 | 手机为固定底部面板（左右 10px、底部 10px + 安全区、最大高 `min(72vh, 560px)`、内部滚动、z-index 140）；普通弹幕的设置/取色面板从底部发弹幕面板内打开，面板保持打开 |
| 评论 / AI 输入 | 评论正文、回复、AI 提问、搜索框在手机播放页均为 16px；评论设置按钮约 30px、评论按钮 32px；评论输入条 dock 逻辑不变 |
| 舞台拖拽 | 只拖动文字本体；额外 `::before` 命中区向四周扩 14px，小字也容易按住；`touch-action:none` |
| 长标题 | 推荐视频标题允许任意断行（`overflow-wrap:anywhere`），超长不可断词不会撑宽手机布局视口；正文/标题/评论沿用原有换行规则 |

## 6. 设置与取色面板（手机例外）

桌面/平板（>760px）维持原行为：设置面板与取色面板**始终锚定在按钮正上方 10px**，不翻到下方；JS 只做水平夹取。顶部 sticky header 的层级仍高于它们。桌面/平板的模式/字号自定义菜单也保持不变。

≤760px 且手机版式生效时：

- `.danmaku-bar`（连同设置按钮、颜色、自定义色和新的字号/位置分段）位于底部发弹幕面板内。设置按钮与自定义色按钮仍打开原来的 `#danmakuSettings` / `#dmColorPicker`，但两者改为 `position: fixed` 的**底部面板**，由 CSS 负责左右/底部定位；内联的桌面锚点 `left/width` 由 JS 清空。
- `#danmakuSettings[data-side="sheet"]`、`#dmColorPicker[data-side="sheet"]`；桌面/平板仍为 `data-side="above"`。
- 底部面板 z-index 140，高于发弹幕面板（130）、遮罩（120）、导航（80）与视频（50）；登录小窗（650）仍在其上。可用关闭按钮、外部点击或 Esc 关闭；关闭后发弹幕面板保持打开，焦点回到设置/自定义色按钮。
- 旧的图标式模式/字号包装（`#dmModeControl` / `#dmSizeControl`）只保留在桌面流程并在手机面板中隐藏；手机改用 `.dm-mobile-options` 两行分段按钮，同样驱动 `#danmakuMode` / `#danmakuSize`。
- Esc 顺序：先关设置/取色面板，再关发弹幕面板；全部关闭后焦点回胶囊/原按钮。

## 7. 给未来 App 的建议

1. 用本页的 ID / `data-watch-tab` / `data-watch-panel` 做路由与深链映射（例如通知点开评论 → `WatchMobileTabs.activate('comments')`；编辑入口 → `activate('danmaku')`；发弹幕 → `openComposer()`）。
2. 监听 `watch:tabschange`、`watch:composerchange` 同步原生导航状态、埋点或滚动复位，不要读取内部父子关系。
3. 用 `body.watch-mobile-dm` / `watch-mobile-dm-editing` 判断视频是否处于吸顶编辑态；用 `body.watch-mobile-comments` / `watch-mobile-comments-paused` 判断评论视频是播放吸顶还是继续播放条；用 `dm-composer-open` 判断底部弹幕面板。评论与高级态都不应显示小窗/浮层。
4. 编辑器控件外观可复用现有 `.dm-*` 语义与尺寸；提交协议仍是 `POST /api/danmaku/{filename}` 的 `normal` / `advanced` / `bas` 三种 `kind`（见 [advanced-danmaku.md](advanced-danmaku.md)）。
5. 手机端有底部安全区（`env(safe-area-inset-bottom)`）；原生外壳应保留对应底部 inset，并在键盘弹出时抬升发弹幕面板。
6. 大触控目标遵循“紧凑但可点”：高频主操作（发送、预览/发送工作室）44px；导航/输入/步进/分段等按上表 27–40px；所有可输入文字仍 ≥16px，避免 iOS 聚焦放大。

## 8. 代码与验证

- `static/watch-mobile-tabs.js`：DOM 迁移/还原、tab 状态、吸顶测量、滚动对齐、ARIA/键盘、评论视频暂停/继续条、底部发弹幕面板与焦点陷阱、小窗事件、公开 API v2。
- `templates/player.html`：`#watchMobileNav`、`#watchMobileResumeBar`、`#watchMobileDmEntry`、`#dmComposerSheet`、`#watchMobileOverviewPanel`、`#watchMobileDmPanel`、`.dm-mobile-options`、设置/取色面板的移动 sheet 分支、普通弹幕发送后的 `danmaku:sent`。
- `static/style.css`：v28 手机紧凑头部/首页两列、全宽视频与三标签导航、简介扁平互动、评论吸顶与继续播放条、底部发弹幕面板、紧凑编辑器；所有播放页专属规则只在 ≤760px 生效。
- `static/danmaku-studio.js`：进入工作室时优先交给 `WatchMobileTabs.reveal()`。
- `static/player-mini.js`：导航/头部感知的最小 `top`；简介小窗↩ 回到页面顶部；评论/高级阻止小窗；监听 `watch:tabschange`。
- `static/player-controls.js`：取色面板在手机清空桌面锚点并标记 `data-side="sheet"`；字号/位置分段按钮与隐藏 select 双向同步。
- 验证：隔离沙箱中的 v28 手机 E2E（375×667、320×568、390×844、英文 320、游客/登录、1360 桌面、760/761 与 1200↔375↔320↔1200 还原）覆盖首页两列与紧凑头部、三标签 ARIA/键盘/API v2、简介结构、评论播放吸顶与暂停/继续/结束、底部发弹幕面板（字号/位置/颜色/设置/发送/游客登录）、吸顶编辑与触控拖拽、草稿保留、小窗、无横向溢出；并配合完整回归矩阵。
- v28 实测（2027-01-01，隔离沙箱）：新增 `watch-mobile-tabs-e2e.js` **19/19 组**通过（A 空简介；B 首页两列+紧凑头部；C 桌面 1360；D 760/761；E 简介结构；F 键盘+API v2；G1 评论暂停/继续/结束/已看完重开；G2 评论发帖/回复命中；H1 紧凑编辑器 375 与 320；H2 触控拖拽/草稿/删除；I1 底部发弹幕面板；I2 设置/取色/发送载荷；I3 评论与高级上打开面板、320 适配、Esc 只关面板；I4 游客登录续发与 Esc 焦点；J 小窗；K 长标题/长列表；L 播放量不变；M 响应式 DOM 还原；N 英文 320）。公开回归 **20/20 套件**全绿（`comments`、`comments-redesign`、`online-player-resume`、`settings-header-guard`、`danmaku-text-drawing`、offline 系列等）；高级沙箱 `advanced` 24/24、`register-modal` 7/7、`comment-dock` 19 项、`hybrid` 8/8。`mini-player` 1–6 通过后仍停在既有触屏小窗点按暂停问题（非本轮改动）。`go test ./...`、`go vet ./...` 与 Node 内核测试通过。清单见临时目录 `v28-e2e-manifest.md`。
