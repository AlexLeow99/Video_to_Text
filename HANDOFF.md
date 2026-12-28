# SummaVox AI（Video_to_Text）交接文档 / Handoff

> 给接手的 agent（dsh）与开发者：本文件汇总项目现状、全部需求沿革、架构与约定。
> 生成时间：2026-12-28。当前版本：main 分支最新（已推送 https://github.com/AlexLeow99/Video_to_Text）。

## 1. 项目是什么

视频转文字 Web 应用：上传视频 / 导入 YouTube 链接 → ffmpeg 提取音频 → 语音转写生成
WebVTT 字幕（本地 faster-whisper，或配置后走云端 OpenAI 兼容转写 API）→ DeepSeek
生成结构化摘要 → 播放页带弹幕、图片/GIF 评论、AI 问答、字幕多语言翻译；用户系统 +
视频管理。UI 支持中/英文（cookie）、深/浅主题 + 自定义主题色（localStorage）。

## 2. 技术栈与架构

- **后端：Go**（单二进制 `summavox.exe`）：`net/http` 1.22 路由、`html/template`、
  纯 Go SQLite（`modernc.org/sqlite`）、`x/crypto/pbkdf2` 密码哈希（werkzeug 兼容格式）
- **Python 仅两个工具角色**：`converter/transcribe.py`（faster-whisper 本地转写，
  stdout 输出 `PROGRESS n`）；`python -m yt_dlp`（YouTube 下载）
- **ffmpeg / ffprobe** CLI：mp4 转码、16k 单声道 wav、缩略图、时长
- **前端**：`templates/*.html`（`layout.html` 外壳 + 每页 `{{define "content"}}/{{define "scripts"}}`）、
  `static/style.css`、`static/app.js`（`window.T/TF` i18n、主题/主题色、lightbox）

### 模块地图（改哪里→看哪里）

| 内容 | 位置 |
| --- | --- |
| 环境变量/路径/语言与模型列表 | `internal/config/config.go` |
| DB 架构、查询、旧库迁移、启动备份 | `internal/store/`（`store.go` `legacy.go` `password.go` `backup.go`） |
| DeepSeek 提示词与调用 | `internal/ai/deepseek.go` |
| ffmpeg 封装 | `internal/media/ffmpeg.go` |
| 转写（云端/本地子进程，进度解析） | `internal/transcribe/transcribe.go` |
| 后台任务管线（下载→转换→转写→摘要→进度） | `internal/pipeline/pipeline.go` |
| 中/英词典（约 130 词条） | `internal/i18n/i18n.go` |
| 路由表/会话/页面/API | `internal/web/`（`server.go` 是路由总表） |
| 页面模板与 JS | `templates/`、`static/` |
| 语言基准 | `benchmarks/`（`run_bench.ps1` 一键复现） |

### 关键机制

- **后台任务**：上传后立即 303 跳转 `/player/<filename>`；`pipeline.Start` 起 goroutine 跑
  下载/转换/缩略图/wav/转写/摘要，阶段+百分比写 DB；前端 1.5s 轮询 `/api/status/<fn>`，
  ready/failed 自动刷新。API 写入数据接口全套已有（danmaku/comments/ask）。
- **弹幕引擎**（`templates/player.html` 第一段 `<script>`）：位置是 `video.currentTime`
  的纯函数（rAF 引擎 `engineTick`）；`active` Map 按 id 幂等生成；暂停自动冻结（T 不变时不写
  DOM）；seek 用 `rebuildAt` 按回看窗口重建；开关只是 `visibility` 切换（位置保留）。
  高级参数：`mode` scroll/top/bottom、`size` s/m/l、自定义颜色。
- **i18n**：服务端 `internal/i18n`（cookie `lang`，en/zh），客户端 `window.I18N`
  注水 + `T()/TF()`。
- **认证**：HMAC-SHA256 签名 cookie `sess`（7 天）；密码 pbkdf2:sha256（werkzeug 同格式）。
- **数据保护**：`database.db` 与 `static/{videos,audios,subtitles,images,user,uploads}`
  是 gitignored 真实数据；**任何维护/更新都不得删除**。每次启动自动快照到
  `backups/database-<ts>.db`（保留 10 份）；恢复=停机后拷回 `database.db`（含 -wal/-shm）。

## 3. 需求沿革（用户要求 → 落地情况）

1. 原始项目：大学作品 Flask + vendored g4f（几十个 provider）——只作历史，见 git 首个提交。
2. **g4f → DeepSeek API**；删不必要的功能/彩蛋；更好 UI：✅ 全部完成（`internal/ai`）。
3. **新增弹幕 + 评论区图片/GIF**：✅（`danmaku`/`comments` 表、`/api/*`、播放页）。
4. 仓库接入 git、`.env` 填 DeepSeek key、推送 GitHub、`summavox.exe` 本地可运行：✅。
5. 免费转写方案：云端可选（Groq/SiliconFlow/OpenAI 兼容，`TRANSCRIBE_API_KEY` 配置即
   自动取代本地模型，不配回退本地 whisper）：✅ 已实现并文档化。
6. **上传即跳转 + 后台处理 + 进度条**（不阻塞用户体验）：✅（异步管线 + 轮询进度 UI）。
7. **黑/白主题 + 自定义主题色 + UI 多语言**：✅（头部控件；en/简中）。
8. **模块化 + 自选高性能语言**：✅ 整体 Go 重写（单 exe、goroutine、低内存），Python 只留
   两个工具脚本；`benchmarks/` 有 Go/Bun/Node/Python 对照实测。
9. 弹幕修复：发送重复/关开丢失位置/暂停不停 → 视频时间驱动引擎重写 ✅；
   附带"高级弹幕"（顶部/底部固定、字号、自定义色）✅；顺手修了 struct JSON tag 缺失导致的
   "加载后旧弹幕不显示"隐藏 bug ✅。
10. 拖拽上传误报"不是视频" → 改扩展名白名单校验 ✅；"更新后内容清空" → 用户数据被误清
   （维护失误），已立规矩 + 启动自动备份恢复 ✅。

## 4. 环境与配置

- `.env`（**本地已配置 DEEPSEEK_API_KEY，绝不入库**；仓库只有 `.env.example`）
- 主要 env：`DEEPSEEK_API_KEY`、`DEEPSEEK_MODEL`（默认 deepseek-chat）、
  `TRANSCRIBE_API_KEY` / `TRANSCRIBE_BASE_URL` / `TRANSCRIBE_MODEL`（配置后走云转写；
  `TRANSCRIBE_PROVIDER=local` 强制本地）、`SECRET_KEY`、`DB_PATH`、`PORT`（默认 :5000）、
  `WHISPER_DEVICE` / `WHISPER_COMPUTE_TYPE`
- 依赖：Go 1.22+（构建用）；ffmpeg/ffprobe 在 PATH；Python 包 `faster-whisper`、`yt-dlp`
  （`requirements.txt`）

## 5. 构建与运行

```powershell
go build -o summavox.exe .     # 本机 Go 在 C:\Program Files\Go\bin（当前会话可临时加 PATH）
$env:Path += ';C:\Program Files\Go\bin'
.\summavox.exe                 # 监听 http://127.0.0.1:5000 （PORT 可覆盖）
```

首次使用某个 whisper 模型会自动下载（本地模式）；GPU 缺 CUDA 库时 `converter/transcribe.py`
会自动回退 CPU int8。

## 6. 测试与验证方式（历来做法，供 dsh 复用）

- **E2E**：启动 `summavox.exe`（**务必用 `PORT=<测试端口>` + `DB_PATH=<临时文件>` 隔离，
  避免污染真实数据**），用 Python `requests` 脚本跑：注册/登录→上传 3 秒 ffmpeg 合成测试片
  （tiny 模型）→轮询 `/api/status/<fn>` 到 ready→校验产物（mp4/png/wav/vtt）→弹幕/评论/
  问答/删除级联；测试完只删临时 DB 与临时文件。
- **模板内 JS**：`node --check` 校验——从 `templates/*.html` 抽出 `<script>` 块，先把
  `{{...}}` 替换成 `1`，**逐块**检查（各块的 `const FILENAME` 会互相冲突，别拼在一起）。
- **基准**：`pwsh benchmarks/run_bench.ps1`（Go/Bun/Node/Python 对照，结果在
  `benchmarks/README.md`）。
- 提交推送：`git add -A; git commit -m ...; git push origin main`（本机凭证已配置，
  非交互设置 `$env:GIT_TERMINAL_PROMPT='0'; $env:GCM_INTERACTIVE='never'`）。
  ⚠️ 在 PowerShell 里 `git commit` 与 `git push` 不要并行/同批调用，按顺序执行。

## 7. 数据安全规矩（务必遵守）

1. **绝不删除** `database.db`（含 -wal/-shm）与 `static/{videos,audios,subtitles,images,user,uploads}`。
2. 测试一律 `DB_PATH` 指向临时文件 + 非 5000 端口；备份目录 `backups/` 里只有真实启动快照，测试后别动。
3. `.env` 永不入库、不在日志/文档里贴出 key。
4. 启动即备份（`store.BackupDatabase`）：10 份滚动；恢复=停机拷回。

## 8. 已知限制 / 可做候选（用户明确拒绝的不做）

- 弹幕的**翻译/折叠/智能筛选**：用户明确说不需要，勿加。
- 可做未做：YouTube 导入时优先用视频自带字幕（提过一次）；弹幕密度/透明度设置。
- 背景任务在进程内 goroutine：中途重启会留下 `processing` 记录，需删除重传（UI 已支持）。
- 无 CSRF 防护（单机演示场景）；会话 cookie HMAC 无轮换。
- 用户名限制 ASCII `[\w.-]{3,32}`；头像为 Canvas 裁剪后的 PNG 直存。

## 9. 提交历史（main）

| commit | 内容 |
| --- | --- |
| f45ea2b | 原始大学作品（Flask + g4f） |
| 38f20a1 | g4f→DeepSeek；faster-whisper/ffmpeg/yt-dlp；弹幕+图片评论+暗色 UI |
| cc325dc | 异步处理+进度条；云转写；深浅主题+主题色；中英文 i18n |
| 68600a7 | **整体 Go 重写**（单二进制、goroutine 管线、同功能） |
| 44582a2 | 跨语言基准（Go/Bun/Node/Python） |
| 6daf63d | 弹幕引擎重写修复 + 顶部/底部/字号/自定义色 + JSON tag 修复 |
| 8d26e1c | 拖拽上传扩展名校验；数据保护 + 启动自动备份 |

## 10. 给接手 agent 的最短路径

1. `git pull` 拿最新 main；读本文件 + `README.md`（模块地图同源）。
2. 要改功能先在上表找到对应文件（每个功能一个文件，已刻意保持小而清晰）。
3. 改完：`go build` → 用第 6 节方式冒烟（隔离 DB）→ commit + push。
4. 碰数据库：只能加列（`ensureTableColumns`），不准删列/删数据。
