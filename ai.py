"""DeepSeek API helpers - replaces g4f everywhere.

Reads configuration from environment variables (a .env file in the project
root is loaded automatically when present):

    DEEPSEEK_API_KEY    required, your DeepSeek API key (https://platform.deepseek.com)
    DEEPSEEK_BASE_URL   optional, default https://api.deepseek.com
    DEEPSEEK_MODEL      optional, default deepseek-chat  (deepseek-reasoner also works)

Public functions:
    summarize(vtt_text, title, lang)   -> structured summary for a video
    translate_vtt(vtt_text, lang)      -> translated WebVTT text
    ask(vtt_text, question, lang)      -> Q&A about the video transcript
"""

import os
import requests

PROJECT_DIR = os.path.dirname(os.path.abspath(__file__))


def _load_env_file(path=os.path.join(PROJECT_DIR, ".env")):
    """Tiny .env loader (KEY=VALUE lines) - avoids a python-dotenv dependency."""
    if not os.path.isfile(path):
        return
    with open(path, "r", encoding="utf-8") as file:
        for line in file:
            line = line.strip()
            if not line or line.startswith("#") or "=" not in line:
                continue
            key, _, value = line.partition("=")
            key = key.strip()
            value = value.strip().strip('"').strip("'")
            if key:
                os.environ.setdefault(key, value)


_load_env_file()

# DeepSeek's context window is 64k tokens; keep some headroom for the prompt.
MAX_TRANSCRIPT_CHARS = 60000


class AIError(Exception):
    """Raised for any DeepSeek API problem (missing key, network, bad reply)."""


def _read_static(name):
    path = os.path.join(PROJECT_DIR, "static", name)
    if not os.path.isfile(path):
        return ""
    with open(path, "r", encoding="utf-8") as file:
        return file.read()


def chat(messages, model=None, temperature=0.7, max_tokens=2048, timeout=300):
    """Call the DeepSeek chat completions endpoint and return the reply text."""
    api_key = os.environ.get("DEEPSEEK_API_KEY", "").strip()
    if not api_key:
        raise AIError(
            "DeepSeek API key is not configured. "
            "Set DEEPSEEK_API_KEY in your environment or in a .env file."
        )
    base_url = os.environ.get("DEEPSEEK_BASE_URL", "https://api.deepseek.com").rstrip("/")
    payload = {
        "model": model or os.environ.get("DEEPSEEK_MODEL", "deepseek-chat"),
        "messages": messages,
        "temperature": temperature,
        "max_tokens": max_tokens,
        "stream": False,
    }
    try:
        response = requests.post(
            f"{base_url}/chat/completions",
            json=payload,
            headers={
                "Authorization": f"Bearer {api_key}",
                "Content-Type": "application/json",
            },
            timeout=timeout,
        )
    except requests.RequestException as exc:
        raise AIError(f"Could not reach the DeepSeek API: {exc}") from exc

    if response.status_code != 200:
        try:
            detail = response.json().get("error", {}).get("message", "")
        except ValueError:
            detail = (response.text or "")[:200]
        raise AIError(f"DeepSeek API error ({response.status_code}): {detail}")

    try:
        return response.json()["choices"][0]["message"]["content"]
    except (KeyError, IndexError, TypeError, ValueError) as exc:
        raise AIError("Unexpected response from the DeepSeek API.") from exc


def summarize(vtt_text, title, lang="English"):
    """Generate the structured summary defined in static/prompt.txt."""
    prompt = _read_static("prompt.txt")
    system = (
        prompt.strip()
        + f"\nThe language in which you generate results must be {lang}."
    )
    user = (
        f"The video original title is '{title}'. "
        f"The following content is the .VTT file:\n{vtt_text[:MAX_TRANSCRIPT_CHARS]}"
    )
    return chat(
        [{"role": "system", "content": system}, {"role": "user", "content": user}]
    ).strip()


def _strip_code_fences(text):
    text = text.strip()
    if text.startswith("```"):
        lines = text.splitlines()
        if lines and lines[0].startswith("```"):
            lines = lines[1:]
        if lines and lines[-1].strip().startswith("```"):
            lines = lines[:-1]
        text = "\n".join(lines).strip()
    return text


def translate_vtt(vtt_text, target_lang):
    """Translate a WebVTT file, preserving timestamps and formatting."""
    prompt = _read_static("subtitlePrompt.txt").strip() or (
        "Your task is to translate .VTT files and completely preserve the format."
    )
    system = prompt + f" Target language: {target_lang}."
    user = (
        f"Translate the following .VTT file into {target_lang}. "
        "Preserve timestamps and the exact WebVTT format. "
        "Output only the translated file text, without any explanation or markdown fences.\n\n"
        f"{vtt_text[:MAX_TRANSCRIPT_CHARS]}"
    )
    reply = chat(
        [{"role": "system", "content": system}, {"role": "user", "content": user}],
        temperature=0.2,
        max_tokens=4096,
    )
    return _strip_code_fences(reply)


def ask(vtt_text, question, lang="English"):
    """Answer a question about the video using its transcript as context."""
    system = (
        "You are a helpful assistant answering questions about a video, based on "
        f"its subtitle transcript. Answer in {lang}. If the transcript does not "
        "contain the answer, say so honestly instead of guessing."
    )
    user = (
        f"Transcript (.VTT):\n{vtt_text[:MAX_TRANSCRIPT_CHARS]}\n\n"
        f"Question: {question}"
    )
    return chat(
        [{"role": "system", "content": system}, {"role": "user", "content": user}],
        max_tokens=1024,
    ).strip()
