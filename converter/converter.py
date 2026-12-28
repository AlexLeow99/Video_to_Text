"""Video / audio conversion helpers built on the ffmpeg CLI.

Replaces the old moviepy-based implementations: no Python-level video
processing, no moviepy/pydub dependencies - only ffmpeg must be installed.
"""

import json
import os
import shutil
import subprocess


class ConversionError(Exception):
    """Raised when ffmpeg/ffprobe fails or is missing."""


def ffmpeg_available():
    return shutil.which("ffmpeg") is not None and shutil.which("ffprobe") is not None


def _run(cmd):
    if not ffmpeg_available():
        raise ConversionError(
            "ffmpeg/ffprobe not found. Install ffmpeg and make sure it is on PATH."
        )
    result = subprocess.run(cmd, capture_output=True, text=True)
    if result.returncode != 0:
        lines = (result.stderr or "").strip().splitlines()
        detail = lines[-1] if lines else "unknown error"
        raise ConversionError("ffmpeg failed: " + detail)


def convert_to_mp4(input_file, output_file):
    """Transcode almost any video into a browser friendly H.264/AAC mp4."""
    _run([
        "ffmpeg", "-y", "-i", input_file,
        "-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
        "-c:a", "aac", "-b:a", "160k",
        "-movflags", "+faststart",
        output_file,
    ])


def convert_to_wav(input_file, output_file):
    """Extract a 16 kHz mono wav - the ideal input for speech recognition."""
    _run([
        "ffmpeg", "-y", "-i", input_file,
        "-vn", "-ac", "1", "-ar", "16000",
        output_file,
    ])


def extract_thumbnail(video_file, output_png, at_seconds=1.0):
    """Grab a poster frame as PNG. Retries from 0s if the requested time fails."""
    for seek in (at_seconds, 0.0):
        cmd = ["ffmpeg", "-y", "-ss", str(seek), "-i", video_file,
               "-frames:v", "1", "-vf", "scale=640:-2", output_png]
        try:
            _run(cmd)
            if os.path.isfile(output_png) and os.path.getsize(output_png) > 0:
                return
        except ConversionError:
            continue
    raise ConversionError("could not extract a thumbnail frame")


def get_duration(video_file):
    """Return duration in seconds (0.0 when unknown)."""
    if not ffmpeg_available():
        return 0.0
    result = subprocess.run(
        ["ffprobe", "-v", "error", "-show_entries", "format=duration",
         "-of", "json", video_file],
        capture_output=True, text=True,
    )
    if result.returncode != 0:
        return 0.0
    try:
        return float(json.loads(result.stdout or "{}").get("format", {}).get("duration", 0.0))
    except (ValueError, TypeError):
        return 0.0
