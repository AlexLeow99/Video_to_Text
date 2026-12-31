# 手机端播放页 UI 契约（≤760px，未来 App 蓝本）

本文描述在线播放页 `/player/<filename>` 在手机宽度（`max-width: 760px`，以 iPhone SE 375×667 为第一目标、兼容 320×568）下的结构、状态、交互与稳定接口。桌面与平板（>760px）保持原有布局；离线缓存播放器（`/offline`）使用独立模板，不在这套三分类条内。

## 1. 布局

```
.site-header                      概览/评论：sticky；高级弹幕：static（让视频吸顶）
.player-wrap                      视频 + 控制条 + 编辑舞台；高级弹幕 tab 内 sticky top:0
h1.watch-title / publish banner
.watch-engagement                 点赞、收藏、缓存、播放量
#watchMobileTabs                  吸顶三段分类条：简介·推荐 | 评论 | 高级弹幕
  #watchMobileOverviewPanel       作者信息（.uploader-row 仍在其前，仅概览显示）
                                  视频简介 #summaryPanel、AI 问答 #askPanel
                                  #watchMobileRelatedSlot（推荐视频 #relatedVideos 移入）
  #commentsSection                评论区（独立，不带入简介）
  #watchMobileDmPanel             普通弹幕输入 .danmaku-bar + #danmakuSide
                                  其中 #danmakuSide = 弹幕列表 + 高级弹幕工作室
```

- 三个内容区同时只有一个是可见的；`hidden` 属性是最终状态。
- 进房默认 **简介·推荐**。标题和互动按钮在所有 tab 上方始终可见；发布提示也留在上方。
- 桌面 DOM 不变：`watch-mobile-tabs.js` 只在 ≤760px 才移动节点；放大回桌面时恢复 `.danmaku-bar`、`#danmakuSide`、`#relatedVideos` 的原始父节点和位置。
- 三个面板在手机上都有最小高度（按吸顶 chrome 高度计算），因此即使评论或弹幕列表很短，切 tab 也能把目标区准确放到吸顶条下方，并让分类条真正吸住。

### 吸顶关系与 CSS 变量

| 状态 | 分类条位置 | 视频/头部 | 目标滚动位置 |
| --- | --- | --- | --- |
| 简介 / 评论 | `top: var(--watch-mobile-header-h)`，z-index 80 | `.site-header` sticky；视频不吸顶 | 目标区顶部 = header + tabs + 8px |
| 高级弹幕 | `top: var(--watch-player-h)`，z-index 80 | `.site-header` 改为 static；`.player-wrap` sticky `top:0`，z-index 50 | 编辑时定位到工作室（`#danmakuSide`）；列表时定位到 `#watchMobileDmPanel`；再保证文字输入框位于底部操作条上方 |
| 桌面 >760px | 分类条 `hidden` + `display:none` | 原布局 | 不滚动、不改 DOM |

JS 在 `<html>` 上实时写入：`--watch-mobile-header-h`、`--watch-player-h`、`--watch-mobile-tabs-h`。`--watch-player-h` 在小窗播放激活时取 `#playerMiniSpacer` 的自然占位高度，而不是小窗自身的尺寸。窗口/字体/登录状态导致头部或视频高度变化时由 `ResizeObserver` 自动刷新。

## 2. 稳定选择器

未来 App 或深链脚本应优先使用下表的 ID / `data-*` 属性；不要依赖移动节点后的父子顺序。

| 元素 | 选择器 | 说明 |
| --- | --- | --- |
| 分类条容器 | `#watchMobileTabs` | `role="tablist"`、`aria-label`、`data-active-tab`、`hidden`（桌面） |
| 三个 tab | `#watchTabOverview` / `#watchTabComments` / `#watchTabDanmaku` | `role="tab"`、`aria-selected`、`aria-controls`、`tabindex` 0/-1；`data-watch-tab="overview\|comments\|danmaku"` |
| 概览面板 | `#watchMobileOverviewPanel` | 仅手机 `role="tabpanel"`、`aria-labelledby="watchTabOverview"`；桌面 `display:contents` 透明参与布局 |
| 评论区 | `#commentsSection` | 仅手机 `role="tabpanel"`、`aria-labelledby="watchTabComments"`；桌面恢复无 role 的原样 |
| 高级弹幕面板 | `#watchMobileDmPanel` | 模板自带 `role="tabpanel"`、`aria-labelledby="watchTabDanmaku"`；`data-watch-panel="danmaku"` |
| 作者行 | `.watch-main .uploader-row` | 仅在概览显示（手机） |
| 简介 / AI 问答 | `#summaryPanel` / `#askPanel` | 有条件渲染；随概览显示/隐藏 |
| 推荐视频 | `#relatedVideos` | 在桌面位于 `.watch-side`；手机移入 `#watchMobileRelatedSlot`（位于概览内） |
| 普通弹幕输入 | `.danmaku-bar` | 手机被移入 `#watchMobileDmPanel` 顶部；桌面回到播放器下方 |
| 弹幕侧栏 | `#danmakuSide` | 手机移入 `#watchMobileDmPanel`；包含列表与工作室 |
| 弹幕列表 | `#dmSideList` | 内层“弹幕列表”面板 |
| 工作室 | `#danmakuStudio` | 隐藏/显示仍由 `danmaku-studio.js` 的 `hidden` 决定 |
| 空概览提示 | `#watchMobileOverviewEmpty` | 无简介、无 AI 问答、无推荐视频时在概览内显示 |
| 编辑舞台 | `#dmStudioStage` / `#dmStudioItem` | 覆盖在视频上的编辑层；只有文字本体（含扩展触控区）可拖动 |

`body` 上的状态：

| 状态 | 含义 |
| --- | --- |
| `body.watch-mobile-tabs-ready` | 三分类条控制器已接管手机播放页 |
| `body.watch-mobile-comments` | 当前是评论 tab；小窗播放被禁用，避免遮挡回复表单与评论操作 |
| `body.watch-mobile-dm` | 当前是高级弹幕 tab；视频吸顶、小窗播放被禁用、切走时隐藏残留舞台 |
| `body.watch-mobile-dm-editing` | 高级弹幕 tab 且工作室打开；视频控制条、继续播放按钮、编辑角标让位，整个视频成为舞台 |
| `body[data-watch-tab]` | 当前 tab 值（`overview` / `comments` / `danmaku`）；仅手机存在 |
| `#watchMobileTabs[data-active-tab]` | 同上，供样式/测试/宿主同步 |

## 3. JS API 与事件

```js
window.WatchMobileTabs = {
  version: 1,
  breakpoint: 760,
  tabs: ['overview', 'comments', 'danmaku'],
  isMobile(),                         // 当前是否已应用手机布局
  getActive(),                        // 'overview' | 'comments' | 'danmaku'
  activate(tab, { scroll: true, focus: false, source: 'api' }),
  reveal(),                           // 重新对齐当前 tab 的吸顶滚动位置
  refresh(),                          // 重新测量 header/player/tabs 高度
};
```

- `activate('comments', { scroll: true })` 适合 App 深链或“查看评论”按钮；`scroll:false` 只切状态。
- 每次切换（以及初始进入手机布局、放大回桌面）在 `document` 上派发：

```js
document.addEventListener('watch:tabschange', e => {
  // e.detail = { tab, previous, mobile, source }
});
```

- 键盘：←/→ 循环、Home/End 首尾；焦点跟随活动 tab（活动 tab `tabindex=0`，其余 `-1`）。
- 小窗播放器：手机上**只在简介·推荐 tab** 可用；评论与高级弹幕 tab 期间 `window.VideoMiniPlayer.isActive()` 为 false（`player-mini.js` 的 `blocked()` 检查 `body.watch-mobile-comments` / `body.watch-mobile-dm`）。评论 tab 禁用以避免小窗盖住回复表单与评论操作；高级弹幕 tab 由吸顶视频代替。离开这些 tab 后恢复原有滚动小窗行为；切回时若小窗正开着，会在同一帧收回到播放位置再吸顶。
- 工作室打开时 `danmaku-studio.js` 不再自己滚动，而是调用 `WatchMobileTabs.reveal()`；`enterAdvanced` 的桌面/平板旧滚动逻辑保留。

## 4. 行为矩阵

| 操作 | 已登录 | 游客 |
| --- | --- | --- |
| 进入“高级弹幕” | 自动打开工作室（可视化关键帧、草稿初始化或保留） | 显示普通弹幕输入（只读）+ 弹幕列表；发送按钮禁用 |
| 点内层“高级弹幕” | 打开工作室 | 打开当前页登录小窗；登录成功后可继续进入 |
| 切到其他外层 tab | 若工作室打开：停止预览、关闭工作室、保留草稿；切回自动重新打开 | 无工作室可关 |
| 切走时正在发送 | `exitAdvanced` 原本会拒绝关闭；仍通过 `body:not(.watch-mobile-dm)` 强制隐藏舞台/预览，发送完成后再关闭并恢复列表 | — |
| 点内层“弹幕列表” / 发送成功 | 工作室关闭；`WatchMobileTabs` 自动把“输入条 + 弹幕列表”滚回吸顶条下方 | — |
| 发送普通弹幕 | 从 `#danmakuInput` / `#danmakuSend` 发送，成功后新行立即进入 `#dmSideListItems` | 输入只读、按钮禁用 |
| 在评论 tab 回复/操作 | 小窗禁用（`watch-mobile-comments`），回复表单、取消/发送与评论菜单不被遮挡 | 同左 |
| 缩放窗口跨过 760px | 手机↔桌面节点、role、hidden、body class 全部恢复/重建；活动 tab 状态保留 | 同左 |

草稿（文字、字号、关键帧、BAS 源码等）保存在工作室 JS 状态中：外层 tab 切走再回来不会丢失；页面刷新才会重置。内置的“弹幕列表 / 高级弹幕”内层切换仍保留。

## 5. 触控与可读性规格

| 控件 | 手机规格 |
| --- | --- |
| 三分类条 | 每个 tab 等宽、最小高度 **44px**；圆角分段条，活动项用强调色填充 |
| 普通弹幕输入条 | 两行网格：`弹幕开关 / 设置 / 输入框 / 发送`（均 44px）；第二行是颜色（可横向滑动）、自定义色、模式、字号（40/44px）；输入框 16px |
| 工作室标签 | 内层“弹幕列表 / 高级弹幕”与外层“可视化 / BAS”均最小高度 44px |
| 步进器 / 数值框 | `−` / `+` 均为 **44×44**；数字框高 44、宽 68、字号 **16px**；滑杆可点区域高 28px |
| 文本域 | “弹幕文字”最小高 92px、可自动增高到 260px；BAS 文本域最小高 220px；字号 16px |
| 其他输入 | 字体/时长/缓动/颜色、关键帧字段、时间输入均高 44px、字号 16px（避免 iOS Safari 聚焦放大） |
| 关键帧 / 底部动作 | 关键帧按钮、添加/删除链接均 ≥44px；`预览动画`、`发送到弹幕` 均 **48px** 高并平分底部 |
| 底部操作条 | sticky 底部，带安全区 padding；空状态行不占位；进入编辑时保证文字输入框位于它上方 |
| 弹幕列表行 | 最小高 44px；删除按钮 38px；确认按钮 40px |
| 视频控制条 | 单行不换行（质量/倍速文字 `nowrap`）；音量滑杆隐藏；≤420px 隐藏画中画；≤360px 隐藏倍速；长时长（`2:34:56 / 2:34:56`）仍不溢出；≤340px 时继续播放三角上移 14px，避免与较高的控制条重叠 |
| 设置 / 取色面板 | 手机为固定底部面板（左右 10px、底部 10px + 安全区、最大高 `min(72vh, 560px)`、内部滚动、z-index 140） |
| 评论 / AI 输入 | 评论正文、回复、AI 提问、搜索框在手机播放页均为 16px |
| 舞台拖拽 | 只拖动文字本体；额外 `::before` 命中区向四周扩 14px，小字也容易按住；`touch-action:none` |
| 长标题 | 推荐视频标题允许任意断行（`overflow-wrap:anywhere`），超长不可断词不会撑宽手机布局视口；正文/标题/评论沿用原有换行规则 |

## 6. 设置与取色面板（手机例外）

桌面/平板（>760px）维持原行为：设置面板与取色面板**始终锚定在按钮正上方 10px**，不翻到下方；JS 只做水平夹取。顶部 sticky header 的层级仍高于它们。

≤760px 且三分类条生效时，视频在高级弹幕 tab 中吸顶、输入条又位于吸顶条下方，按钮上方没有足够空间。因此：

- 面板改为 `position: fixed` 的**底部面板**，由 CSS 负责左右/底部定位；内联的桌面锚点 `left/width` 由 JS 清空。
- `#danmakuSettings[data-side="sheet"]`、`#dmColorPicker[data-side="sheet"]`；桌面/平板仍为 `data-side="above"`。
- 底部面板 z-index 140，高于分类条（80）与头部（100）；可用关闭按钮、外部点击或 Esc 关闭。
- 模式/字号小菜单（`#dmModeMenu` / `#dmSizeMenu`）仍向上弹出，不改成底部面板。

## 7. 给未来 App 的建议

1. 用本页的 ID / `data-watch-tab` / `data-watch-panel` 做路由与深链映射（例如通知点开评论 → `WatchMobileTabs.activate('comments')`；编辑入口 → `activate('danmaku')`）。
2. 监听 `watch:tabschange` 同步原生导航状态、埋点或滚动复位，不要读取内部父子关系。
3. 用 `body.watch-mobile-dm` / `watch-mobile-dm-editing` 判断视频是否处于吸顶编辑态；用 `body.watch-mobile-comments` 判断评论焦点态。这两个态都不应显示自身的小窗/浮层，避免遮挡舞台或回复表单。
4. 编辑器控件外观可复用现有 `.dm-*` 语义与尺寸；提交协议仍是 `POST /api/danmaku/{filename}` 的 `normal` / `advanced` / `bas` 三种 `kind`（见 [advanced-danmaku.md](advanced-danmaku.md)）。
5. 手机端有底部安全区（`env(safe-area-inset-bottom)`）；原生外壳应保留对应底部 inset。

## 8. 代码与验证

- `static/watch-mobile-tabs.js`：DOM 迁移/还原、tab 状态、吸顶测量、滚动对齐、ARIA/键盘、工作室开关、草稿保留、小窗事件、公开 API。
- `templates/player.html`：`#watchMobileTabs`、`#watchMobileOverviewPanel`、`#watchMobileDmPanel`、`.dm-bar-secondary`、移动编辑提示、`#relatedVideos` 包裹、设置面板的移动 sheet 分支。
- `static/style.css`：所有 `body.watch-mobile-tabs-ready` 规则只在 ≤760px 生效；桌面只新增 `.watch-mobile-*` 的隐藏基线与质量文字 `nowrap`。
- `static/danmaku-studio.js`：进入工作室时优先交给 `WatchMobileTabs.reveal()`。
- `static/player-mini.js`：评论与高级弹幕 tab 阻止小窗（仅简介·推荐保留）；监听 `watch:tabschange`。
- `static/player-controls.js`：取色面板在手机清空桌面锚点，标记 `data-side="sheet"`。
- 验证：隔离沙箱中的 v27 移动端冒烟（375×667、320×568、英文 320、游客、桌面 1360、跨 760px 缩放还原）覆盖三分类条 ARIA/键盘、默认与空态、评论/概览/高级弹幕切换、登录/游客、吸顶编辑与触控拖拽、草稿保留、底部面板、普通弹幕发送、控制条不换行、长时长、无横向溢出；并配合完整 E2E 回归。
