"""Optional cloud speech-to-text via an OpenAI-compatible transcription API.

Replaces the local faster-whisper model when configured. Works with:
  - Groq:        TRANSCRIBE_BASE_URL=https://api.groq.com/openai/v1  (model whisper-large-v3)
  - SiliconFlow: TRANSCRIBE_BASE_URL=https://api.siliconflow.cn/v1   (model FunAudioLLM/SenseVoiceSmall)
  - OpenAI:      TRANSCRIBE_BASE_URL=https://api.openai.com/v1       (model whisper-1)
  - any /audio/transcriptions compatible endpoint

Environment variables:
    TRANSCRIBE_API_KEY    required to enable cloud transcription
    TRANSCRIBE_BASE_URL   API base URL (without trailing slash)
    TRANSCRIBE_MODEL      model name
    TRANSCRIBE_PROVIDER   'auto' (default: cloud when key present) or 'local'
"""

import os

import requests


class CloudASRError(Exception):
    """Raised when the cloud transcription API is unreachable or fails."""


def cloud_configured():
    if os.environ.get("TRANSCRIBE_PROVIDER", "auto").strip().lower() == "local":
        return False
    return bool(os.environ.get("TRANSCRIBE_API_KEY", "").strip())


def _srt_to_vtt(srt_text):
    lines = ["WEBVTT", ""]
    for line in srt_text.strip().splitlines():
        if "-->" in line:
            line = line.replace(",", ".")
        lines.append(line)
    return "\n".join(lines) + "\n"


def _write_output(output_path, fmt, text, response):
    if fmt == "vtt":
        if "WEBVTT" not in text[:20].upper():
            text = "WEBVTT\n\n" + text.strip() + "\n"
        content = text
    elif fmt == "srt":
        content = _srt_to_vtt(text)
    else:  # json - no timestamps available
        try:
            body = response.json().get("text", "")
        except ValueError:
            body = text
        content = "WEBVTT\n\n00:00:00.000 --> 99:59:59.000\n" + body.strip() + "\n"
    with open(output_path, "w", encoding="utf-8") as out:
        out.write(content)


def transcribe_cloud(wav_path, output_vtt_path, language_code=None):
    """Upload the wav to the configured API and write the WebVTT output."""
    api_key = os.environ.get("TRANSCRIBE_API_KEY", "").strip()
    base_url = os.environ.get("TRANSCRIBE_BASE_URL", "").strip().rstrip("/")
    model = os.environ.get("TRANSCRIBE_MODEL", "").strip()
    if not (api_key and base_url and model):
        raise CloudASRError(
            "Cloud transcription needs TRANSCRIBE_API_KEY, TRANSCRIBE_BASE_URL "
            "and TRANSCRIBE_MODEL to be set (see .env.example)."
        )
    url = base_url + "/audio/transcriptions"

    attempts = []
    for fmt in ("vtt", "srt", "json"):
        extra = {"response_format": fmt}
        if language_code:
            extra["language"] = language_code
        attempts.append(extra)
        if language_code:  # some providers reject the language field
            attempts.append({"response_format": fmt})

    last_error = ""
    with open(wav_path, "rb") as audio:
        for extra in attempts:
            audio.seek(0)
            data = {"model": model}
            data.update(extra)
            try:
                response = requests.post(
                    url,
                    headers={"Authorization": "Bearer " + api_key},
                    files={"file": (os.path.basename(wav_path), audio, "audio/wav")},
                    data=data,
                    timeout=(15, 900),
                )
            except requests.RequestException as exc:
                raise CloudASRError("Could not reach the transcription API: %s" % exc) from exc
            if response.status_code == 200:
                _write_output(output_vtt_path, extra["response_format"],
                              response.text, response)
                return
            last_error = "%s %s" % (response.status_code, (response.text or "")[:200])
            if response.status_code not in (400, 404, 422):
                break  # auth/server errors: retrying other formats will not help
    raise CloudASRError("Cloud transcription failed: " + last_error)
