# WebVid2Text / SummaVox AI: Video-to-Text Conversion System

A robust AI-driven system designed for efficient video content processing.

## Key Features

- **Audio-to-Subtitle Conversion**: Transcribes video audio into WebVTT subtitles locally with [faster-whisper](https://github.com/SYSTRAN/faster-whisper) (fast, lightweight, no PyTorch required) - or in the **cloud** via any OpenAI-compatible transcription API (Groq / SiliconFlow / OpenAI) when `TRANSCRIBE_API_KEY` is configured.
- **DeepSeek Summary Generation**: Generates a structured summary (title, key takeaways, sentiment, hashtags) from the subtitles via the [DeepSeek API](https://platform.deepseek.com) - replaces the old g4f integration.
- **Background processing with live progress**: Uploads redirect to the player page immediately; conversion, transcription and summarization run in a background thread while the page shows a real-time progress bar (works for YouTube imports too, with download progress).
- **Language-Agnostic Subtitles**: Choose your preferred language for AI translation of subtitles; every translated track becomes selectable in the player.
- **Ask AI about the video**: Q&A over the transcript, answered by DeepSeek.
- **Danmaku (bullet comments)**: Live scrolling comments overlaid on the player, with colors and an on/off toggle.
- **Image / GIF comments**: Post comments with attached images or animated GIFs (lightbox preview, delete your own comments).
- **Theme & language settings**: Light/dark mode toggle, custom accent color picker, and UI language switch (English / 简体中文) in the header.
- **YouTube import**: Download videos from YouTube with yt-dlp (replaces the broken pytube).
- **Video management**: Edit title/subtitles/summary, regenerate summaries, translate subtitles, delete videos.

## What changed from the g4f era

| Old | New |
| --- | --- |
| vendored `g4f/` package (dozens of scraped providers, unstable) | `ai.py` -> DeepSeek API (official, stable, cheap) |
| `whisper` + `torch` (heavy install) | `faster-whisper` (CTranslate2, int8 CPU friendly) |
| `moviepy` / `pydub` for conversion | direct `ffmpeg` CLI calls, no extra Python deps |
| `pytube` (mostly broken these days) | `yt-dlp` |
| rows stored as python-repr text read with `eval()` | typed SQLite tables + `json`-free structured queries, legacy DB auto-migrates |
| plaintext-ish session-only user dicts | hashed passwords (`werkzeug.security`) |
| profile easter egg, 40-line joke loading scripts | removed (cleaner demo) |

## Instructions for Windows

1. Clone the repo and create a virtual environment:

   ```powershell
   python -m venv .venv
   .venv\Scripts\activate
   ```

2. Install requirements:

   ```powershell
   pip install -r requirements.txt
   ```

3. Install ffmpeg (required for conversion; Chocolatey recommended):

   ```powershell
   choco install ffmpeg
   ```

4. Configure the DeepSeek API key:

   ```powershell
   copy .env.example .env
   notepad .env   # set DEEPSEEK_API_KEY=sk-...
   ```

5. Run the application:

   ```powershell
   python main.py
   ```

6. Open the app:

   - http://127.0.0.1:5000/

   (Optional) Expose it with ngrok:

   ```powershell
   choco install ngrok
   ngrok config add-authtoken [YOUR_AUTHTOKEN]
   ngrok http 5000
   ```

## Notes

- The first local transcription downloads the selected Whisper model automatically; `small` is a good CPU default, `large-v3` is the most accurate.
- To skip local models entirely, set `TRANSCRIBE_API_KEY` + `TRANSCRIBE_BASE_URL` + `TRANSCRIBE_MODEL` (see `.env.example`) and transcription runs through the cloud API instead.
- Processing happens in a background thread of the Flask dev server; if you edit code while a job is running (debug reloader restarts the process), that job may stay "Processing" - just delete and re-upload it.
- Data folders are created automatically under `static/` (`videos`, `audios`, `subtitles`, `images`, `user`, `uploads/comments`).
- The old `database` file is migrated automatically into `database.db` on first run (best effort).
- Environment variables: see `.env.example` (`DEEPSEEK_API_KEY`, `TRANSCRIBE_API_KEY`, `SECRET_KEY`, `WHISPER_DEVICE`, ...).
- UI language and theme (dark/light + accent color) are stored in the browser (cookie / localStorage).

## Acknowledgements

- [DeepSeek](https://www.deepseek.com) for the LLM API
- [faster-whisper](https://github.com/SYSTRAN/faster-whisper) for speech recognition
- [yt-dlp](https://github.com/yt-dlp/yt-dlp) for YouTube downloads
- [Carleslc/AudioToText](https://github.com/Carleslc/AudioToText) (original inspiration for subtitle generation)
