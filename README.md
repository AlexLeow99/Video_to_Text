# WebVid2Text / MikuFans: Video-to-Text Conversion System

A robust AI-driven system designed for efficient video content processing.
The web app is now a **modular Go application** (single static binary, low memory,
production HTTP server) with two small Python helpers for speech recognition and
YouTube downloads.

## Module map - find where to fix things

| You want to change...                  | Look at                      |
| -------------------------------------- | ---------------------------- |
| env vars, folders, language/model list | `internal/config/config.go`  |
| DB schema, queries, legacy migration   | `internal/store/` (`store.go`, `legacy.go`, `password.go`) |
| DeepSeek prompts / API calls           | `internal/ai/deepseek.go`    |
| ffmpeg conversion / thumbnail / duration | `internal/media/ffmpeg.go` |
| transcription (cloud API vs local whisper) | `internal/transcribe/transcribe.go` |
| background job stages, progress numbers | `internal/pipeline/pipeline.go` |
| profile center, avatars, public profiles | `internal/web/profile.go`, `internal/web/avatar.go`, `internal/web/public_profile.go`, `internal/store/profile.go`, `templates/profile.html`, `templates/publicProfile.html`, `static/profile.js`, `static/app.js` |
| likes / views / publishing, advanced danmaku | `internal/store/engagement.go`, `internal/web/engagement.go`, `internal/web/danmaku.go`, `static/danmaku-fx.js`, `static/danmaku-studio.js`, `tests/danmaku-fx.test.cjs` |
| UI texts (English / 简体中文)          | `internal/i18n/i18n.go`      |
| routes, pages, sessions, JSON APIs     | `internal/web/` (`server.go` = route table) |
| page markup / JS                       | `templates/` (Go html/template, `layout.html` is the shell) |
| styles, theme colors                   | `static/style.css`           |
| MikuFans logo / favicon                | `static/miku-logo.svg`, `templates/layout.html` |
| shared JS (i18n helper, theme, lightbox) | `static/app.js`            |
| local speech recognition helper        | `converter/transcribe.py`    |

`main.go` only wires `config -> store -> web` and starts the server.

## Key Features

- **Audio-to-Subtitle Conversion**: Transcribes video audio into WebVTT subtitles locally with [faster-whisper](https://github.com/SYSTRAN/faster-whisper) - or in the **cloud** via any OpenAI-compatible transcription API (Groq / SiliconFlow / OpenAI) when `TRANSCRIBE_API_KEY` is configured.
- **Editable video description with tags underneath**: the player now shows a normal **Description** card instead of an “AI Summary” panel. Owners get an **Edit description** shortcut right in the card header (and can still use Manage → Edit) and can write any custom text, including with no usable subtitles at all. AI generation remains an optional convenience when timed subtitle cues exist (a short overview + key points via the [DeepSeek API](https://platform.deepseek.com)); legacy AI guesses stay hidden while the transcript is unusable unless the owner edits/saves the text as their own description. Long descriptions collapse with **Show more / Show less**.
- **Tags below the description**: tags are generated in a separate DeepSeek call from the transcript (5–8 normalized tags, never embedded in the description) and now sit **inside the same player card directly below the description**, Bilibili-style, as plain labels **without a `#` prefix**; a tags-only card keeps its “Tags” heading. In **Edit Video Info**, owners can remove any generated tag, add their own, or click **Generate tags with AI** to refresh the list; tags persist in the `uploads.tags` column and are searchable.
- **WebVTT template shortcut in the subtitle editor**: **Edit Video Info** shows a WebVTT placeholder when the subtitle field is empty and a single **Insert template** button that stays available even when subtitles already exist. The separate expandable “WebVTT subtitle template” explanation panel has been removed; the subtitle page uses the same placeholder and insert button. If existing subtitles already contain timed cues, the button asks for confirmation before replacing them with the template.
- **Live subtitle preview while editing**: the video in **Edit Video Info** now previews the textarea’s current WebVTT in real time, without saving. A caption overlay follows playback, seeking and cue boundaries; typing an edit immediately updates the visible cue, including multiline cues, overlapping cues, inline WebVTT markup (stripped to plain text) and entities. The status line below the video reports the number of valid cues and flags malformed lines (missing `WEBVTT` header, bad timing, missing blank separators) so timing can be debugged before saving. **Insert template** also refreshes the preview. The overlay stays above the native video controls at desktop and 320/390px mobile widths, and no longer relies on a stale `<track>` element.
- **Top-center notifications**: flash and in-page toasts now appear at the top-center of the viewport **above the sticky header**, instead of the old upper-right position where they could be covered by the navigation bar.
- **Background processing with live progress**: uploads redirect to the player page immediately; conversion, transcription and summarization run on a background goroutine while the page shows a real-time progress bar (YouTube imports show download progress too).
- **Language-Agnostic Subtitles**: AI-translated subtitle tracks become selectable in the player.
- **Ask AI about the video**: Q&A over the transcript, answered by DeepSeek. The question input and its **Send** button use separate rows, so the button label never wraps into two lines (the button spans the row on narrow screens).
- **Comments with reactions, replies and moderation**: every comment has a like/dislike toggle (per-user, switchable and cancellable), inline **Reply**, and a `⋯` action menu. Replies form one-level threads with a “Replying to @user” context; replying to a reply stays in the same thread. The video owner can pin one top-level comment to the top (with a Pinned badge) or unpin it, and can delete any comment; comment authors can delete their own. Deleting a thread also removes its replies, reactions and attached images. The menu also offers copying a comment link and opening comment settings.
- **Comment blocked words**: a **Comment settings** popover (also reachable from the comment menu or the hidden-count notice) stores a per-browser blocked-word list in `localStorage` (`mikufans.commentSettings.v1`). Words are separated by newlines/commas/semicolons, matched case-insensitively as substrings against comment text, and hide matching comments and their replies immediately; a notice shows how many comments are hidden and reopens the settings. The list persists across reloads and has a Clear action.
- **Danmaku (bullet comments)**: live scrolling comments overlaid on the player, with colors and an on/off toggle.
- **Image / GIF comments**: attach images or animated GIFs to comments (lightbox preview, delete your own comments).
- **Theme & language settings**: light/dark mode, custom accent colour and UI language (English / 简体中文). For guests these live in the compact header controls (inline SVG language caret, palette, sun/moon theme toggle, search and upload plus, with a custom dark language menu instead of a native `<select>` popup). For signed-in users the standalone header controls disappear: **theme, accent colour and language are all consolidated inside the avatar popup**. Accent colours re-theme foreground text, icons and primary buttons with automatically derived readable contrast; AI/secondary actions (regenerate summary, generate tags, subtitle tools) use a distinct accent-tinted soft style rather than a fixed blue fill, and destructive actions use an outlined red style, so changing the accent never merges two filled buttons into the same colour. The header search field and search button join into one seamless pill: the field is rounded only on the left with no right border, and the button is rounded only on the right, so there is no gap or doubled seam at any width.
- **Bilibili-style avatar popup**: hovering or clicking the header avatar opens a profile card instead of the old five-link dropdown. It shows the avatar, display name, `@handle`, bio, public video/comment/danmaku stats (loaded from the existing profile-preview API), shortcut rows for **Profile / Manage Videos / Upload Video / Upload YouTube Video**, a compact preferences block (segmented Dark/Light theme, 8 accent swatches + custom colour picker, English/简体中文 segmented language) and Logout. The card has a full-width hover bridge, click-to-pin, outside-click/Escape dismissal, keyboard traversal, a fitted scrollable height on short/mobile viewports (fits 320/390px) and updates immediately after in-place login.
- **Icon-first player controls**: danmaku toggle, danmaku settings, colors, mode, size, send and like/dislike are fixed-size SVG controls with delayed localized tooltips; tooltips show **only while the pointer is hovering** and disappear as soon as it leaves (the delay is ~0.6s, and clicking never leaves a pinned tooltip behind). Likes/dislikes show only the icon and count — no language-dependent button widths. The old standalone Advanced-danmaku toolbar button was replaced by the settings button; open the advanced editor from the sidebar's **Advanced danmaku** tab (the settings popover no longer has an editor shortcut).
- **Site-styled player pickers**: the danmaku mode and text-size controls are custom dropdown menus (mouse + arrow keys + Enter/Escape, outside-click to close) instead of native OS `<select>` popups, and the custom color button opens a styled picker with a saturation/brightness square, hue slider, hex input and quick presets instead of the browser's native color dialog. Both follow the site theme and fit 390/320px viewports.
- **Custom video control bar**: the browser's native `<video controls>` UI is replaced by an overlaid YouTube-style bar: a thin accent progress line (played + buffered) with hover-time preview and click/keyboard seeking, play/pause, `current / duration`, playback speed, subtitle track selection, mute + volume slider, picture-in-picture when supported, and fullscreen for the whole player (danmaku remains visible). Controls auto-hide during playback and return on pointer/touch interaction or pause; they are hidden while the advanced editor stage is active. The control row collapses the volume slider/PiP below 700px and fits down to 320px without horizontal overflow.
- **Danmaku settings & blocked words**: the compact, explanation-free settings popover opens **above the settings button** and then stays **fixed in place while the page scrolls** (no re-anchoring, no height shrinking, no extra scrollbar appearing mid-scroll). It has independent type switches for **Scrolling, Top, Bottom and Advanced/BAS**, so the global toggle can finally hide every type including advanced effects and BAS scripts. **Opacity (0–100%) affects all types** (it multiplies with per-keyframe opacity), while **text size (50–200%) and speed (25–300%) affect only scrolling/top/bottom danmaku** — advanced/BAS keep their own font size, duration and keyframes. Speed scales scrolling velocity and top/bottom hold time. Blocked words (one per line or comma-separated, case-insensitive substring) hide matching normal text, advanced effect text and BAS text; separate checkboxes choose whether the list applies to **Advanced / BAS** and/or **Regular danmaku**. Settings apply instantly, persist in `localStorage`, show a custom-settings dot on the button, and can be reset to defaults.
- **In-place login modal**: guest "Log In" buttons open a small accessible dialog on the current page instead of navigating to `/login`. Submitting fetches `/login` as JSON; the modal closes, the header switches to the signed-in account menu, and the player's controls (danmaku composer, advanced studio entry, reactions, comment form) become usable immediately. There is no page reload: the same DOM and the same video element stay in place, so playback continues uninterrupted. Login-required clicks on a reaction or the advanced-danmaku tab complete after login (the like is applied / the studio opens), and a failed login shows its error inline in the dialog.
- **MikuFans branding**: an original full-body Hatsune Miku **flat single-colour silhouette** in the Miku green sampled from the supplied reference (`#3CC399`): long twin tails, headset and boots are one solid vector path with **no outlines, internal lines, cutout details or other colours**; it serves as the header logo and SVG favicon (364×549 viewBox).
- **Profile center**: drag-and-drop or click-to-upload avatar with an offline Canvas cropper (drag/zoom, keyboard + touch), editable display name, private email and bio, password change, video/comment/danmaku activity stats, recent uploads, and quick actions. Avatar handling is fully self-hosted with no CDN dependency.
- **Public profiles for guests**: author avatars and names on cards, player uploader rows, comments and recommendations open a compact popover bubble in the avatar's **upper-right quadrant**, with the bubble's **bottom edge aligned to the avatar's bottom edge**. It flips left (also bottom-aligned) or falls back above/below on extreme narrow screens to stay inside the viewport, and closes on outside click or Esc. Only the bubble's "View full profile" button navigates to `/u/<username>`, which shows public bio, ready uploads and public activity totals. Email and draft/failed uploads are never exposed.
- **Likes, dislikes, views and publishing**: signed-in viewers can like/dislike (toggle, switch, cancel), the player shows counts and a positive-rating percentage, views increment on player loads, and owners can publish/unpublish finished videos from Manage Videos. Unpublished or unfinished records are hidden from guests, search, related videos and public profiles.
- **Advanced danmaku studio + BAS**: the player's right-hand panel (height aligned to the video on desktop) defaults to a live danmaku list with millisecond timestamps and click-to-seek; choosing its "Advanced danmaku" tab or the toolbar button swaps that same panel to a responsive, self-hosted visual editor with draggable text, multiple keyframes, X/Y/Z motion, X/Y/Z rotation, scale, opacity, color interpolation, font/outline/shadow and easing. **The editing stage now sits directly over the actual video** instead of at the top of the side panel, so X/Y/Z and rotation slider edits update the danmaku live over the video even while the controls are scrolled into view; drag the text on the video to set its position (empty areas still pass clicks to the native video controls). **The custom video control bar stays visible and clickable while the advanced studio (editing stage and preview) is open**: the progress bar sits above the stage, so you can click/drag to jump to any timestamp, then use `Current time` to capture that position; controls only auto-hide during normal playback. **Every slider has a numeric input and −/+ stepper buttons**: type an exact value (e.g. `37.5°`, `0.35`) or step with the buttons (font size 0.5, outline/depth/scale 0.05, opacity 0.01, rotation 1°); range and number stay in sync and out-of-range/blank entries are clamped or reverted. The number boxes and +/- buttons are borderless and transparent at rest; their frame and panel background appear only while hovering that control group or focusing the field, keeping the panel uncluttered. Adding a keyframe inserts it **after the selected frame** (midway to the next one) and selects it; remove sits right beside add, Preview animation sits in the bottom action bar next to Add to danmaku, and the redundant Back-to-danmaku-list button was removed (use the tab-bar `×`, `Esc`, or the Danmaku list tab). The time/status/action footer is sticky at the panel bottom with equal-height Preview animation and Add to danmaku buttons. Preview renders directly over the actual video layer and follows video playback: pausing the video freezes the animation, playing resumes it, and stopping preview pauses playback. **When the preview's own duration elapses (or the video ends first) it removes itself and pauses instead of leaving its final frame on screen**; the static editing stage stays hidden until the next edit so no final frame lingers. Clicking **Stop preview** manually returns straight to the editing stage showing the selected keyframe, and selecting any keyframe or changing the time immediately brings the stage back after an auto-finish too. A `MM:SS.mmm` danmaku-time locator seeks to an exact millisecond timestamp and is used as the send time; **play/pause and native video seeks never rewrite this field, which is user-controlled** — type a time or click `Current time` (which captures the current playhead and pauses playback) explicitly. A safe zero-dependency BAS text-script parser supports `def text`, `set` / `then set`, parallel sets and multi-object text animations, with `.bas` / `.txt` file import or paste; see [docs/advanced-danmaku.md](docs/advanced-danmaku.md) for the supported subset and official references.
- **Danmaku list deletion with author/owner permissions**: each row in the danmaku list has a trash action when the signed-in viewer is allowed to remove it. A **video's owner can delete every danmaku on that video**, while **any other signed-in user can delete only their own danmaku**; guests see no delete action. Clicking the trash icon opens an inline "Delete this danmaku?" confirmation (Delete / Cancel); the row and the live on-video bullet disappear immediately, the list count and empty state update, and focus moves to the next row. The same rule is enforced server-side by `DELETE /api/danmaku/{filename}/{id}` (401 guest, 403 non-author/non-owner, 404 wrong video or missing row, and IDs are scoped to the video so they cannot be crossed between uploads). Deleting your own danmaku is reflected in your public danmaku count.
- **YouTube import** via yt-dlp, video management, subtitle editing/translation.

## Build & Run (Windows)

1. Install tools:

   ```powershell
   winget install --id GoLang.Go        # Go toolchain (build only)
   choco install ffmpeg                 # ffmpeg + ffprobe
   pip install -r requirements.txt      # faster-whisper + yt-dlp (Python helpers)
   ```

2. Configure the DeepSeek API key:

   ```powershell
   copy .env.example .env
   notepad .env   # set DEEPSEEK_API_KEY=sk-...
   ```

3. Build and run:

   ```powershell
   go build -o summavox.exe .
   .\summavox.exe
   ```

   (or `go run .` during development)

4. Open http://127.0.0.1:5000/

### Why Go?

- single static binary (`summavox.exe`), no interpreter or package install for the web layer
- low memory footprint (~70 MB RSS under load on the test machine) and millisecond startup
- goroutines for background jobs with live progress; `net/http` is production grade
- explicit package layout: every feature lives in one small, predictable file

## Notes

- The first local transcription downloads the selected Whisper model automatically; `small` is a good CPU default.
- To skip local models entirely, set `TRANSCRIBE_API_KEY` + `TRANSCRIBE_BASE_URL` + `TRANSCRIBE_MODEL` (see `.env.example`) and transcription runs through the cloud API instead.
- **Profile/avatar details**: the browser crops locally and uploads a PNG; Go validates and decodes the actual image, center-crops/re-encodes it to a clean 512×512 PNG, and replaces the avatar atomically. Files are addressed by immutable user ID, while legacy `username.png` avatars remain readable. Removed avatars are archived, not deleted. See [docs/profile-redesign.md](docs/profile-redesign.md) for the language/architecture decision and API list.
- **Persistent login sessions (7-day sliding expiry)**: the `sess` cookie is `HttpOnly`, `SameSite=Lax`, signed, and valid for **7 days after your last activity**. Every page view / API request re-issues it with a fresh 7-day expiry, so using the site keeps you logged in; the session only expires (and its cookie is cleared) after **seven full days with no activity**. Sessions survive restarts and rebuilds: when `SECRET_KEY` is unset (or still the old public fallback), the server creates a private random signing key at gitignored `.session-secret` on first start and reuses it afterwards. Keep `.session-secret` when backing up/migrating the folder (deleting it logs everyone out); alternatively set a strong `SECRET_KEY` in `.env`. Logout clears the cookie. By default the server binds only to `127.0.0.1`; `PORT` changes the port.
- Processing happens on background goroutines; if you stop the server mid-job, that record may stay "Processing" - delete and re-upload it.
- Data folders are created automatically under `static/` (`videos`, `audios`, `subtitles`, `images`, `user`, `uploads/comments`).
- **Your data is preserved across updates**: `database.db`, the `static/` runtime folders and `.session-secret` are gitignored, so `git pull` / rebuilding the exe never touches them. On every start the app also snapshots `database.db` into `backups/` (newest 10 kept). To restore: stop the app, copy `backups/database-YYYYMMDD-HHMMSS.db` back to `database.db` (copy its `-wal`/`-shm` files too if present), then start again. The auto-generated `.session-secret` is what keeps existing logins valid across restarts—keep it when migrating folders.
- A legacy g4f-era `database` file (python-repr rows) is migrated automatically into `database.db` on first run (best effort).
- Environment variables: see `.env.example` (`DEEPSEEK_API_KEY`, `TRANSCRIBE_API_KEY`, `SECRET_KEY`, `WHISPER_DEVICE`, `PORT`, ...).
- UI language and theme (dark/light + accent color) are stored in the browser (cookie / localStorage).

## Acknowledgements

- [DeepSeek](https://www.deepseek.com) for the LLM API
- [faster-whisper](https://github.com/SYSTRAN/faster-whisper) for speech recognition
- [yt-dlp](https://github.com/yt-dlp/yt-dlp) for YouTube downloads
- [modernc.org/sqlite](https://gitlab.com/cznic/sqlite) for the pure-Go SQLite driver
- [Carleslc/AudioToText](https://github.com/Carleslc/AudioToText) (original inspiration for subtitle generation)
