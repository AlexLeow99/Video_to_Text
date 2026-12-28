#!/usr/bin/env python
# coding: utf-8
"""SummaVox AI (WebVid2Text) - Flask web app.

Pipeline: upload video / YouTube URL -> ffmpeg (mp4 + wav + thumbnail)
-> faster-whisper (WebVTT subtitle) -> DeepSeek API (summary, translation, Q&A)
plus danmaku (bullet comments) and image/GIF comments on the player page.
"""

import base64
import io
import os
import re
import subprocess
import sys
import threading
import uuid
from datetime import datetime
from functools import wraps

from flask import (Flask, Response, abort, flash, jsonify, redirect,
                   render_template, request, send_file, session, url_for)
from PIL import Image
from werkzeug.security import check_password_hash, generate_password_hash

import ai
import db
from converter.converter import (ConversionError, convert_to_mp4, convert_to_wav,
                                 extract_thumbnail, get_duration)
from i18n import LANGUAGES, T, current_dict, get_lang

BASE_DIR = os.path.dirname(os.path.abspath(__file__))
STATIC_DIR = os.path.join(BASE_DIR, "static")
VIDEOS_DIR = os.path.join(STATIC_DIR, "videos")
AUDIOS_DIR = os.path.join(STATIC_DIR, "audios")
SUBTITLES_DIR = os.path.join(STATIC_DIR, "subtitles")
IMAGES_DIR = os.path.join(STATIC_DIR, "images")
USER_DIR = os.path.join(STATIC_DIR, "user")
COMMENTS_DIR = os.path.join(STATIC_DIR, "uploads", "comments")

app = Flask(__name__)
app.secret_key = os.environ.get("SECRET_KEY", "summavox-dev-secret-change-me")
app.config["MAX_CONTENT_LENGTH"] = 4 * 1024 * 1024 * 1024  # 4 GB upload limit

# Whisper model choices (faster-whisper / CTranslate2)
modelList = ["tiny", "base", "small", "medium", "large-v1", "large-v2", "large-v3"]

# (display name, whisper language code). None = auto-detect.
VIDEO_LANGUAGES = [
    ("Auto-Detect", None),
    ("English", "en"),
    ("Chinese", "zh"),
    ("Malay", "ms"),
    ("Cantonese", "yue"),
    ("Japanese", "ja"),
    ("Korean", "ko"),
    ("French", "fr"),
    ("German", "de"),
    ("Spanish", "es"),
    ("Portuguese", "pt"),
    ("Russian", "ru"),
    ("Arabic", "ar"),
    ("Hindi", "hi"),
    ("Thai", "th"),
    ("Vietnamese", "vi"),
    ("Indonesian", "id"),
    ("Turkish", "tr"),
    ("Italian", "it"),
    ("Dutch", "nl"),
]

ALLOWED_VIDEO_EXTS = {".mp4", ".mov", ".mkv", ".avi", ".webm", ".m4v",
                      ".flv", ".wmv", ".ts", ".mpg", ".mpeg", ".3gp"}
ALLOWED_IMAGE_EXTS = {".png", ".jpg", ".jpeg", ".gif", ".webp"}
MAX_COMMENT_IMAGE_BYTES = 8 * 1024 * 1024
DANMAKU_COLORS = ["#ffffff", "#fb7299", "#00a1d6", "#ffd166", "#7bd88f", "#c084fc"]
ACCENT_PRESETS = ["#fb7299", "#00a1d6", "#7bd88f", "#ffd166", "#c084fc",
                  "#60a5fa", "#f97316", "#ef4444"]


@app.context_processor
def inject_globals():
    return {"T": T, "JS_I18N": current_dict(), "current_lang": get_lang(),
            "ui_languages": LANGUAGES, "accent_presets": ACCENT_PRESETS}


@app.route("/set-language/<lang>")
def set_language(lang):
    response = redirect(request.referrer or url_for("index"))
    if lang in dict(LANGUAGES):
        response.set_cookie("lang", lang, max_age=365 * 24 * 3600, samesite="Lax")
    return response


def ensure_dirs():
    for directory in (VIDEOS_DIR, AUDIOS_DIR, SUBTITLES_DIR, IMAGES_DIR,
                      USER_DIR, COMMENTS_DIR):
        os.makedirs(directory, exist_ok=True)


ensure_dirs()
db.init_db()


def now_str():
    return datetime.now().strftime("%Y-%m-%d %H:%M")


def getLanguagesList():
    path = os.path.join(STATIC_DIR, "languages.txt")
    with open(path, "r", encoding="utf-8") as file:
        return [line.strip() for line in file if line.strip()]


def subtitle_path(name):
    return os.path.join(SUBTITLES_DIR, name + ".vtt")


def read_subtitle(filename):
    path = subtitle_path(filename)
    if not os.path.isfile(path):
        return ""
    with open(path, "r", encoding="utf-8", errors="replace") as file:
        return file.read()


def setSubtitle(filename, subtitle):
    with open(subtitle_path(filename), "w", encoding="utf-8") as file:
        file.write(subtitle)


def getLanguageTarget(filename):
    """List language variants that already have a translated .vtt on disk."""
    targets = []
    for lang in getLanguagesList():
        if os.path.exists(subtitle_path(filename + "_" + lang)):
            targets.append(lang)
    return targets


def unique_filename(stem):
    base = re.sub(r"[^\w\u4e00-\u9fff-]+", "-", stem or "").strip("-_")[:60] or "video"
    candidate = base
    counter = 2
    while (db.query_one("SELECT id FROM uploads WHERE filename = ?", (candidate,))
           or os.path.exists(os.path.join(VIDEOS_DIR, candidate + ".mp4"))
           or os.path.exists(subtitle_path(candidate))):
        candidate = "%s-%d" % (base, counter)
        counter += 1
    return candidate


def generateSubtitle(filename, model, language_code, progress_cb=None):
    """Transcribe <filename>.wav into <filename>.vtt.

    Uses the configured cloud API when available (converter/cloud_asr.py),
    otherwise runs converter/transcribe.py (faster-whisper) locally and
    streams live progress through progress_cb (0-100).
    """
    wav = os.path.join(AUDIOS_DIR, filename + ".wav")
    output = subtitle_path(filename)
    from converter import cloud_asr
    if cloud_asr.cloud_configured():
        try:
            cloud_asr.transcribe_cloud(wav, output, language_code)
        except cloud_asr.CloudASRError as exc:
            raise RuntimeError(str(exc)) from exc
        if progress_cb:
            progress_cb(100)
        if not os.path.isfile(output):
            raise RuntimeError("Cloud transcription produced no subtitle file.")
        return
    script = os.path.join(BASE_DIR, "converter", "transcribe.py")
    cmd = [sys.executable, script, wav, "--model", model,
           "--language", language_code or "auto", "--output_dir", SUBTITLES_DIR]
    proc = subprocess.Popen(cmd, cwd=BASE_DIR, text=True,
                            stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    tail = []
    for line in proc.stdout:
        line = line.strip()
        if line.startswith("PROGRESS "):
            try:
                pct = int(line.split()[1])
            except (IndexError, ValueError):
                continue
            if progress_cb:
                progress_cb(max(0, min(100, pct)))
        elif line:
            tail.append(line)
            tail = tail[-10:]
    exit_code = proc.wait()
    if exit_code != 0:
        raise RuntimeError("Transcription failed: " + (tail[-1] if tail else "unknown error"))
    if not os.path.isfile(output):
        raise RuntimeError("Transcription failed: no subtitle file was produced.")


def set_job(filename, progress=None, stage=None):
    """Update a background job's progress and/or stage (status stays processing)."""
    fields, params = [], []
    if progress is not None:
        fields.append("progress = ?")
        params.append(max(0, min(100, int(progress))))
    if stage is not None:
        fields.append("stage = ?")
        params.append(stage)
    if not fields:
        return
    params.append(filename)
    db.execute("UPDATE uploads SET " + ", ".join(fields) + " WHERE filename = ?",
               tuple(params))


def download_youtube(filename, url):
    """Download a YouTube video to <filename>_raw.mp4, reporting progress (2-12)."""
    import yt_dlp

    state = {"last": -1}

    def progress_hook(data):
        if data.get("status") != "downloading":
            return
        total = data.get("total_bytes") or data.get("total_bytes_estimate") or 0
        if not total:
            return
        pct = 2 + int(data.get("downloaded_bytes", 0) / total * 10)
        pct = min(12, pct)
        if pct != state["last"]:
            state["last"] = pct
            set_job(filename, pct, "downloading")

    options = {
        "format": "bv*[ext=mp4]+ba[ext=m4a]/b[ext=mp4]/b",
        "outtmpl": os.path.join(VIDEOS_DIR, filename + "_raw.%(ext)s"),
        "noplaylist": True, "quiet": True, "no_warnings": True,
        "merge_output_format": "mp4",
        "progress_hooks": [progress_hook],
        "postprocessors": [{"key": "FFmpegVideoRemuxer",
                            "preferedformat": "mp4"}],
    }
    with yt_dlp.YoutubeDL(options) as ydl:
        ydl.extract_info(url, download=True)
    raw_path = os.path.join(VIDEOS_DIR, filename + "_raw.mp4")
    if not os.path.exists(raw_path):
        candidates = [f for f in os.listdir(VIDEOS_DIR)
                      if f.startswith(filename + "_raw.")]
        if not candidates:
            raise RuntimeError("Downloaded file not found.")
        raw_path = os.path.join(VIDEOS_DIR, candidates[0])
    return raw_path


def run_pipeline(filename, raw_path, title, video_language, model, summary_lang,
                 source="upload", source_url=""):
    """Background job: download (YouTube) -> convert -> thumbnail -> wav
    -> transcribe -> summarize. Progress/stage/status are stored in the DB
    and polled by the player page."""
    try:
        if source == "youtube" and source_url:
            set_job(filename, 2, "downloading")
            raw_path = download_youtube(filename, source_url)
        set_job(filename, 14, "converting")
        mp4_path = os.path.join(VIDEOS_DIR, filename + ".mp4")
        convert_to_mp4(raw_path, mp4_path)
        if (os.path.abspath(raw_path) != os.path.abspath(mp4_path)
                and os.path.exists(raw_path)):
            os.remove(raw_path)
        set_job(filename, 20, "thumb")
        try:
            extract_thumbnail(mp4_path, os.path.join(IMAGES_DIR, filename + ".png"))
        except ConversionError:
            pass  # the thumbnail is optional
        duration = get_duration(mp4_path)
        set_job(filename, 24, "audio")
        convert_to_wav(mp4_path, os.path.join(AUDIOS_DIR, filename + ".wav"))
        set_job(filename, 28, "transcribing")
        language_code = dict(VIDEO_LANGUAGES).get(video_language)

        def on_transcribe_progress(pct):
            set_job(filename, 28 + int(pct * 0.46))

        generateSubtitle(filename, model, language_code, on_transcribe_progress)
        set_job(filename, 78, "summarizing")
        subtitle = read_subtitle(filename)
        summary, ai_error = "", ""
        try:
            if subtitle.strip():
                summary = ai.summarize(subtitle, title, summary_lang)
        except ai.AIError as exc:
            ai_error = str(exc)
        set_job(filename, 96, "finishing")
        db.execute(
            "UPDATE uploads SET title = ?, duration = ?, summarize = ?, "
            "status = 'ready', progress = 100, stage = 'done', error = ? "
            "WHERE filename = ?",
            (title, duration, summary, ai_error[:500], filename))
        # the record may have been deleted while the job was running
        if not db.query_one("SELECT id FROM uploads WHERE filename = ?", (filename,)):
            for path in (os.path.join(VIDEOS_DIR, filename + ".mp4"),
                         os.path.join(IMAGES_DIR, filename + ".png"),
                         os.path.join(AUDIOS_DIR, filename + ".wav"),
                         subtitle_path(filename)):
                if os.path.isfile(path):
                    try:
                        os.remove(path)
                    except OSError:
                        pass
    except Exception as exc:  # job must always end in a clean state
        db.execute(
            "UPDATE uploads SET status = 'failed', stage = 'failed', error = ? "
            "WHERE filename = ?", (str(exc)[:500], filename))
        if raw_path and os.path.exists(raw_path):
            try:
                os.remove(raw_path)
            except OSError:
                pass


def login_required(view):
    @wraps(view)
    def wrapped(*args, **kwargs):
        if not session.get("user"):
            flash(T("flash.please_login"), "error")
            return redirect(url_for("login"))
        return view(*args, **kwargs)
    return wrapped


def owned_record(filename):
    """Fetch an upload record and ensure the logged-in user owns it."""
    record = db.query_one("SELECT * FROM uploads WHERE filename = ?", (filename,))
    if not record:
        abort(404)
    if record.get("username") != session.get("user"):
        abort(403)
    return record


def valid_image_blob(blob):
    try:
        with Image.open(io.BytesIO(blob)) as img:
            img.verify()
        return True
    except Exception:
        return False


# ---------------------------------------------------------------- pages

@app.route("/", methods=["GET", "POST"])
def index():
    user = session.get("user")
    search = (request.values.get("searchBox") or "").strip()
    if search:
        like = "%" + search + "%"
        records = db.query(
            "SELECT * FROM uploads WHERE title LIKE ? OR summarize LIKE ? "
            "ORDER BY id DESC", (like, like))
    else:
        records = db.query("SELECT * FROM uploads ORDER BY id DESC")
    return render_template("index.html", user=user, records=records, search=search)


@app.route("/register", methods=["GET", "POST"])
def register():
    if request.method == "GET":
        return render_template("register.html", user=session.get("user"),
                               username="", email="")
    username = (request.form.get("username") or "").strip()
    email = (request.form.get("email") or "").strip()
    password = request.form.get("password") or ""
    repassword = request.form.get("repassword") or ""
    error = None
    if not re.fullmatch(r"[\w.-]{3,32}", username):
        error = T("flash.reg_bad_username")
    elif not re.fullmatch(r"[^@\s]+@[^@\s]+\.[^@\s]+", email):
        error = T("flash.reg_bad_email")
    elif len(password) < 6:
        error = T("flash.reg_short_pw")
    elif password != repassword:
        error = T("flash.reg_mismatch")
    elif db.query_one("SELECT id FROM users WHERE username = ?", (username,)):
        error = T("flash.reg_taken")
    if error:
        flash(error, "error")
        return render_template("register.html", user=session.get("user"),
                               username=username, email=email)
    db.execute(
        "INSERT INTO users (username, email, password_hash, created_at) VALUES (?,?,?,?)",
        (username, email, generate_password_hash(password), now_str()),
    )
    flash(T("flash.reg_success"))
    return redirect(url_for("login"))


@app.route("/login", methods=["GET", "POST"])
def login():
    if request.method == "GET":
        return render_template("login.html", user=session.get("user"), username="")
    username = (request.form.get("username") or "").strip()
    password = request.form.get("password") or ""
    row = db.query_one("SELECT * FROM users WHERE username = ?", (username,))
    if not row or not check_password_hash(row["password_hash"], password):
        flash(T("flash.invalid_login"), "error")
        return render_template("login.html", user=session.get("user"), username=username)
    session["user"] = username
    flash(T("flash.welcome", name=username))
    return redirect(url_for("index"))


@app.route("/logout", methods=["POST"])
def logout():
    session.pop("user", None)
    flash(T("flash.logged_out"))
    return redirect(url_for("index"))


@app.route("/avatar/<username>")
def avatar(username):
    """Serve the uploaded avatar, or a generated SVG initial when missing."""
    if not re.fullmatch(r"[\w.-]{1,64}", username):
        abort(404)
    path = os.path.join(USER_DIR, username + ".png")
    if os.path.isfile(path):
        return send_file(path)
    palette = ["#fb7299", "#00a1d6", "#7bd88f", "#ffd166", "#c084fc", "#60a5fa"]
    color = palette[sum(map(ord, username)) % len(palette)]
    letter = (username[:1] or "?").upper().replace("<", "").replace("&", "")
    svg = (
        '<svg xmlns="http://www.w3.org/2000/svg" width="96" height="96">'
        f'<rect width="96" height="96" rx="48" fill="{color}"/>'
        f'<text x="48" y="62" font-family="Arial, sans-serif" font-size="42" '
        f'fill="#ffffff" text-anchor="middle">{letter}</text></svg>'
    )
    return Response(svg, mimetype="image/svg+xml")


@app.route("/profile", methods=["GET", "POST"])
@login_required
def profile():
    username = session["user"]
    if request.method == "POST":
        data = request.get_json(silent=True) or {}
        data_url = data.get("image") or request.form.get("croppedImage") or ""
        if ";base64," in data_url:
            data_url = data_url.split(";base64,", 1)[1]
        try:
            raw = base64.b64decode(data_url)
            img = Image.open(io.BytesIO(raw)).convert("RGB")
            img.thumbnail((256, 256))
            img.save(os.path.join(USER_DIR, username + ".png"), "PNG")
        except Exception:
            return jsonify({"error": "Invalid image data."}), 400
        return jsonify({"ok": True})
    info = db.query_one(
        "SELECT username, email, created_at FROM users WHERE username = ?",
        (username,)) or {}
    video_count = len(db.query(
        "SELECT id FROM uploads WHERE username = ?", (username,)))
    comment_count = len(db.query(
        "SELECT id FROM comments WHERE username = ?", (username,)))
    return render_template("profile.html", user=username, info=info,
                           videoCount=video_count, commentCount=comment_count)


@app.route("/upload", methods=["GET", "POST"])
@login_required
def upload():
    if request.method == "GET":
        return render_template("upload.html", user=session.get("user"),
                               videoLanguages=VIDEO_LANGUAGES, modelList=modelList,
                               summaryLanguages=getLanguagesList())
    file = request.files.get("video")
    if not file or not file.filename:
        flash(T("flash.choose_file"), "error")
        return redirect(url_for("upload"))
    ext = os.path.splitext(file.filename)[1].lower()
    if ext not in ALLOWED_VIDEO_EXTS:
        flash(T("flash.bad_format", ext=ext), "error")
        return redirect(url_for("upload"))
    title = (request.form.get("title") or "").strip() or \
        os.path.splitext(os.path.basename(file.filename))[0]
    video_language = request.form.get("videoLanguage", "Auto-Detect")
    if video_language not in dict(VIDEO_LANGUAGES):
        video_language = "Auto-Detect"
    model = request.form.get("model", "small")
    if model not in modelList:
        model = "small"
    summary_lang = request.form.get("summaryLanguage", "English")
    filename = unique_filename(os.path.splitext(os.path.basename(file.filename))[0])
    raw_path = os.path.join(VIDEOS_DIR, filename + "_raw" + ext)
    try:
        file.save(raw_path)
    except OSError:
        flash(T("flash.save_failed"), "error")
        return redirect(url_for("upload"))
    db.execute(
        "INSERT INTO uploads (filename, title, username, date, model, language, "
        " duration, summarize, summary_lang, source, source_url, status, progress, stage) "
        "VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
        (filename, title, session.get("user") or "", now_str(), model,
         video_language, 0.0, "", summary_lang, "upload", "",
         "processing", 0, "queued"))
    threading.Thread(
        target=run_pipeline,
        args=(filename, raw_path, title, video_language, model, summary_lang,
              "upload", ""),
        daemon=True).start()
    return redirect(url_for("player", filename=filename))


@app.route("/youtube", methods=["GET", "POST"])
@login_required
def youtube():
    if request.method == "GET":
        return render_template("youtube.html", user=session.get("user"),
                               videoLanguages=VIDEO_LANGUAGES, modelList=modelList,
                               summaryLanguages=getLanguagesList())
    url = (request.form.get("url") or "").strip()
    if not url:
        flash(T("flash.yt_need_url"), "error")
        return redirect(url_for("youtube"))
    video_language = request.form.get("videoLanguage", "Auto-Detect")
    if video_language not in dict(VIDEO_LANGUAGES):
        video_language = "Auto-Detect"
    model = request.form.get("model", "small")
    if model not in modelList:
        model = "small"
    summary_lang = request.form.get("summaryLanguage", "English")
    try:
        import yt_dlp
    except ImportError:
        flash(T("flash.yt_no_ytdlp"), "error")
        return redirect(url_for("youtube"))
    try:
        with yt_dlp.YoutubeDL({"quiet": True, "no_warnings": True,
                               "noplaylist": True}) as ydl:
            info = ydl.extract_info(url, download=False)
    except Exception as exc:  # yt-dlp raises many error types
        flash(T("flash.yt_lookup_failed", error=str(exc)[:200]), "error")
        return redirect(url_for("youtube"))
    video_id = re.sub(r"[^\w-]", "", str(info.get("id") or "")) or uuid.uuid4().hex[:8]
    filename = unique_filename("yt-" + video_id)
    title = (request.form.get("title") or "").strip() or info.get("title") or filename
    db.execute(
        "INSERT INTO uploads (filename, title, username, date, model, language, "
        " duration, summarize, summary_lang, source, source_url, status, progress, stage) "
        "VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
        (filename, title, session.get("user") or "", now_str(), model,
         video_language, 0.0, "", summary_lang, "youtube", url,
         "processing", 0, "queued"))
    threading.Thread(
        target=run_pipeline,
        args=(filename, "", title, video_language, model, summary_lang,
              "youtube", url),
        daemon=True).start()
    return redirect(url_for("player", filename=filename))


@app.route("/manageVideo", methods=["GET", "POST"])
@login_required
def manage_video():
    if request.method == "POST":  # "Edit" button -> video info editor
        filename = request.form.get("filename", "")
        record = owned_record(filename)
        return render_template("videoInfo.html", user=session.get("user"),
                               targets=record, subtitle=read_subtitle(filename),
                               summaryLanguages=getLanguagesList())
    targets = db.query("SELECT * FROM uploads WHERE username = ? ORDER BY id DESC",
                       (session.get("user"),))
    return render_template("manageVideo.html", user=session.get("user"),
                           targets=targets)


@app.route("/videoInfo", methods=["POST"])
@login_required
def video_info():
    filename = request.form.get("filename", "")
    owned_record(filename)
    title = (request.form.get("title") or "").strip()
    subtitle = request.form.get("subtitle")
    summarize = request.form.get("summarize")
    summary_lang = request.form.get("summaryLanguage") or None
    if title:
        db.execute("UPDATE uploads SET title = ? WHERE filename = ?", (title, filename))
    if subtitle is not None:
        setSubtitle(filename, subtitle)
    if summarize is not None:
        db.execute("UPDATE uploads SET summarize = ? WHERE filename = ?",
                   (summarize, filename))
    if summary_lang:
        db.execute("UPDATE uploads SET summary_lang = ? WHERE filename = ?",
                   (summary_lang, filename))
    flash(T("flash.changes_saved"))
    return redirect(url_for("manage_video"))


@app.route("/resummarize", methods=["POST"])
@login_required
def resummarize():
    filename = request.form.get("filename", "")
    record = owned_record(filename)
    title = (request.form.get("title") or record["title"]).strip() or record["title"]
    summary_lang = request.form.get("summaryLanguage", "English")
    subtitle = request.form.get("subtitle") or read_subtitle(filename)
    try:
        summary = ai.summarize(subtitle, title, summary_lang)
        db.execute("UPDATE uploads SET summarize = ?, summary_lang = ? "
                   "WHERE filename = ?", (summary, summary_lang, filename))
        flash(T("flash.summary_regenerated"))
    except ai.AIError as exc:
        flash(T("flash.ai_error", error=str(exc)), "error")
    record = db.query_one("SELECT * FROM uploads WHERE filename = ?", (filename,))
    return render_template("videoInfo.html", user=session.get("user"),
                           targets=record, subtitle=subtitle,
                           summaryLanguages=getLanguagesList())


@app.route("/addSubtitle", methods=["GET", "POST"])
@login_required
def add_subtitle():
    filename = request.values.get("filename", "")
    record = owned_record(filename)
    subtitle = request.form.get("subtitle") or read_subtitle(filename)
    return render_template("addSubtitle.html", user=session.get("user"),
                           filename=filename, title=record["title"],
                           subtitle=subtitle,
                           subLang=request.form.get("subLang", ""),
                           languageList=getLanguagesList(),
                           languageTarget=getLanguageTarget(filename))


@app.route("/refreshSubtitle", methods=["POST"])
@login_required
def refresh_subtitle():
    filename = request.form.get("filename", "")
    record = owned_record(filename)
    title = request.form.get("title") or record["title"]
    subtitle = request.form.get("subtitle") or read_subtitle(filename)
    subLang = (request.form.get("subLang") or "").strip()
    if not subLang:
        flash(T("flash.select_sub_lang"), "error")
    else:
        try:
            translated = ai.translate_vtt(subtitle, subLang)
            setSubtitle(filename + "_" + subLang, translated)
            subtitle = translated
            flash(T("flash.translated_saved", lang=subLang))
        except ai.AIError as exc:
            flash(T("flash.ai_error", error=str(exc)), "error")
    return render_template("addSubtitle.html", user=session.get("user"),
                           filename=filename, title=title, subtitle=subtitle,
                           subLang=subLang, languageList=getLanguagesList(),
                           languageTarget=getLanguageTarget(filename))


@app.route("/addSub", methods=["POST"])
@login_required
def add_sub():
    filename = request.form.get("filename", "")
    owned_record(filename)
    subtitle = request.form.get("subtitle") or ""
    subLang = (request.form.get("subLang") or "").strip()
    if subLang:
        setSubtitle(filename + "_" + subLang, subtitle)
    else:
        flash(T("flash.select_sub_lang2"), "error")
    return redirect(url_for("manage_video"))


@app.route("/delete", methods=["POST"])
@login_required
def delete():
    filename = request.form.get("filename", "")
    owned_record(filename)
    db.execute("DELETE FROM uploads WHERE filename = ?", (filename,))
    for path in (os.path.join(VIDEOS_DIR, filename + ".mp4"),
                 os.path.join(IMAGES_DIR, filename + ".png"),
                 os.path.join(AUDIOS_DIR, filename + ".wav")):
        if os.path.isfile(path):
            try:
                os.remove(path)
            except OSError:
                pass
    for fname in os.listdir(SUBTITLES_DIR):
        if fname == filename + ".vtt" or fname.startswith(filename + "_"):
            try:
                os.remove(os.path.join(SUBTITLES_DIR, fname))
            except OSError:
                pass
    for comment in db.query("SELECT image FROM comments WHERE filename = ?",
                            (filename,)):
        if comment.get("image"):
            image_file = os.path.join(STATIC_DIR, comment["image"])
            if os.path.isfile(image_file):
                try:
                    os.remove(image_file)
                except OSError:
                    pass
    db.execute("DELETE FROM comments WHERE filename = ?", (filename,))
    db.execute("DELETE FROM danmaku WHERE filename = ?", (filename,))
    flash(T("flash.video_deleted"))
    return redirect(url_for("manage_video"))


@app.route("/player/<filename>", methods=["GET"])
def player(filename):
    record = db.query_one("SELECT * FROM uploads WHERE filename = ?", (filename,))
    if not record:
        abort(404)
    records = db.query(
        "SELECT * FROM uploads WHERE filename != ? ORDER BY id DESC LIMIT 12",
        (filename,))
    comments = db.query(
        "SELECT * FROM comments WHERE filename = ? ORDER BY id DESC", (filename,))
    return render_template("player.html", user=session.get("user"),
                           targets=record, records=records, filename=filename,
                           languageList=getLanguageTarget(filename),
                           comments=comments,
                           danmakuColors=DANMAKU_COLORS)


# ------------------------------------------------------------ APIs

@app.route("/api/status/<filename>")
def api_status(filename):
    """Progress endpoint polled by the player page while a job is running."""
    row = db.query_one(
        "SELECT status, progress, stage, error FROM uploads WHERE filename = ?",
        (filename,))
    if not row:
        return jsonify({"error": "not found"}), 404
    return jsonify(row)


@app.route("/api/danmaku/<filename>", methods=["GET", "POST"])
def api_danmaku(filename):
    if request.method == "GET":
        rows = db.query(
            "SELECT id, username, content, color, time, created_at FROM danmaku "
            "WHERE filename = ? ORDER BY time ASC, id ASC", (filename,))
        return jsonify(rows)
    user = session.get("user")
    if not user:
        return jsonify({"error": "Please log in to send danmaku."}), 401
    data = request.get_json(silent=True) or {}
    content = str(data.get("content") or "").strip()
    if not content:
        return jsonify({"error": "Danmaku text is empty."}), 400
    content = content[:100]
    color = str(data.get("color") or "#ffffff")
    if not re.fullmatch(r"#[0-9a-fA-F]{6}", color):
        color = "#ffffff"
    try:
        time_point = max(0.0, float(data.get("time", 0)))
    except (TypeError, ValueError):
        time_point = 0.0
    created = now_str()
    new_id = db.execute(
        "INSERT INTO danmaku (filename, username, content, color, time, created_at) "
        "VALUES (?,?,?,?,?,?)",
        (filename, user, content, color, time_point, created),
    )
    return jsonify({"id": new_id, "username": user, "content": content,
                    "color": color, "time": time_point, "created_at": created})


@app.route("/api/comments/<filename>", methods=["GET", "POST"])
def api_comments(filename):
    if request.method == "GET":
        rows = db.query(
            "SELECT * FROM comments WHERE filename = ? ORDER BY id DESC",
            (filename,))
        return jsonify(rows)
    user = session.get("user")
    if not user:
        return jsonify({"error": "Please log in to comment."}), 401
    content = (request.form.get("content") or "").strip()[:500]
    image_rel = None
    file = request.files.get("image")
    if file and file.filename:
        ext = os.path.splitext(file.filename)[1].lower()
        if ext not in ALLOWED_IMAGE_EXTS:
            return jsonify({"error": "Only PNG, JPG, GIF or WebP images are allowed."}), 400
        blob = file.read()
        if len(blob) > MAX_COMMENT_IMAGE_BYTES:
            return jsonify({"error": "Image is too large (max 8 MB)."}), 400
        if blob and not valid_image_blob(blob):
            return jsonify({"error": "The uploaded file is not a valid image."}), 400
        if blob:
            name = uuid.uuid4().hex + ext
            with open(os.path.join(COMMENTS_DIR, name), "wb") as out:
                out.write(blob)
            image_rel = "uploads/comments/" + name
    if not content and not image_rel:
        return jsonify({"error": "Comment is empty."}), 400
    created = now_str()
    new_id = db.execute(
        "INSERT INTO comments (filename, username, content, image, created_at) "
        "VALUES (?,?,?,?,?)",
        (filename, user, content, image_rel, created))
    return jsonify({"id": new_id, "filename": filename, "username": user,
                    "content": content, "image": image_rel, "created_at": created})


@app.route("/api/comments/<filename>/<int:comment_id>/delete", methods=["POST"])
def api_comment_delete(filename, comment_id):
    user = session.get("user")
    if not user:
        return jsonify({"error": "Please log in first."}), 401
    row = db.query_one("SELECT * FROM comments WHERE id = ? AND filename = ?",
                       (comment_id, filename))
    if not row:
        return jsonify({"error": "Comment not found."}), 404
    if row["username"] != user:
        return jsonify({"error": "You can only delete your own comments."}), 403
    if row.get("image"):
        image_file = os.path.join(STATIC_DIR, row["image"])
        if os.path.isfile(image_file):
            try:
                os.remove(image_file)
            except OSError:
                pass
    db.execute("DELETE FROM comments WHERE id = ?", (comment_id,))
    return jsonify({"ok": True})


@app.route("/api/ask/<filename>", methods=["POST"])
def api_ask(filename):
    data = request.get_json(silent=True) or {}
    question = str(data.get("question") or "").strip()[:500]
    if not question:
        return jsonify({"error": "Question is empty."}), 400
    subtitle = read_subtitle(filename)
    if not subtitle.strip():
        return jsonify({"error": "This video has no subtitle to answer from yet."}), 400
    try:
        answer = ai.ask(subtitle, question)
    except ai.AIError as exc:
        return jsonify({"error": str(exc)}), 502
    return jsonify({"answer": answer})


if __name__ == "__main__":
    debug = os.environ.get("FLASK_DEBUG", "1") == "1"
    app.run(host="0.0.0.0", port=5000, debug=debug)
