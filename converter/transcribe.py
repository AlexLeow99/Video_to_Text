"""Transcribe an audio file into subtitles with faster-whisper.

Replaces the vendored AudioToText script (openai-whisper + torch download)
with faster-whisper / CTranslate2: faster, lighter, no PyTorch needed.

Usage:
    python converter/transcribe.py audio.wav --model small --language en \
        --output_dir static/subtitles

The output is written to <output_dir>/<audio stem>.vtt (WebVTT).
--language accepts a Whisper language code (en, zh, ms ...) or 'auto'.
"""

import argparse
import os
import sys
import wave

try:
    from faster_whisper import WhisperModel
except ImportError:
    sys.exit("faster-whisper is not installed. Run: pip install -r requirements.txt")


def format_timestamp(seconds):
    if seconds < 0:
        seconds = 0.0
    total_ms = int(round(seconds * 1000))
    hours, total_ms = divmod(total_ms, 3_600_000)
    minutes, total_ms = divmod(total_ms, 60_000)
    secs, ms = divmod(total_ms, 1000)
    return f"{hours:02d}:{minutes:02d}:{secs:02d}.{ms:03d}"


def load_wav_16k_mono(path):
    """Read a 16 kHz mono 16-bit PCM wav with the stdlib, avoiding PyAV decoding.

    Returns a float32 numpy array in [-1, 1], or None when the file cannot be
    read that way (then the caller falls back to passing the path to whisper).
    """
    try:
        import numpy as np
        with wave.open(path, "rb") as wav:
            if (wav.getnchannels() != 1 or wav.getsampwidth() != 2
                    or wav.getframerate() != 16000):
                return None
            frames = wav.readframes(wav.getnframes())
        return np.frombuffer(frames, dtype=np.int16).astype(np.float32) / 32768.0
    except Exception:
        return None


def write_vtt(segments, output_path):
    with open(output_path, "w", encoding="utf-8") as file:
        file.write("WEBVTT\n\n")
        for index, segment in enumerate(segments, start=1):
            text = segment.text.strip()
            if not text:
                continue
            file.write(f"{format_timestamp(segment.start)} --> {format_timestamp(segment.end)}\n")
            file.write(text + "\n\n")


def collect_segments(segments, info):
    """Materialize segments (raising backend errors) while printing progress."""
    print("PROGRESS 0", flush=True)
    result = []
    duration = getattr(info, "duration", 0) or 0
    last = -1
    for segment in segments:
        result.append(segment)
        if duration > 0:
            pct = min(100, int(segment.end / duration * 100))
            if pct != last:
                last = pct
                print(f"PROGRESS {pct}", flush=True)
    print("PROGRESS 100", flush=True)
    return result


def main():
    parser = argparse.ArgumentParser(description="Transcribe audio to WebVTT with faster-whisper")
    parser.add_argument("audio", help="input audio/video file (16 kHz wav recommended)")
    parser.add_argument("--model", default="small", help="whisper model size (tiny/base/small/medium/large-v3 ...)")
    parser.add_argument("--language", default="auto", help="language code (en/zh/...) or 'auto'")
    parser.add_argument("--output_dir", default="static/subtitles", help="directory for the .vtt output")
    args = parser.parse_args()

    if not os.path.isfile(args.audio):
        sys.exit(f"audio file not found: {args.audio}")

    language = None if args.language.lower() in ("", "auto", "auto-detect") else args.language
    device = os.environ.get("WHISPER_DEVICE", "auto")
    compute_type = os.environ.get("WHISPER_COMPUTE_TYPE", "default")

    model = WhisperModel(args.model, device=device, compute_type=compute_type)
    audio_input = load_wav_16k_mono(args.audio)
    if audio_input is None:
        audio_input = args.audio  # let faster-whisper decode other formats

    try:
        segments, info = model.transcribe(
            audio_input, language=language, beam_size=5, vad_filter=True
        )
        segment_list = collect_segments(segments, info)
    except RuntimeError as exc:
        message = str(exc).lower()
        if device != "cpu" and ("cublas" in message or "cuda" in message
                                or "cudnn" in message):
            print("GPU backend unavailable (" + str(exc) + "), falling back to CPU...",
                  file=sys.stderr)
            model = WhisperModel(args.model, device="cpu", compute_type="int8")
            segments, info = model.transcribe(
                audio_input, language=language, beam_size=5, vad_filter=True
            )
            segment_list = collect_segments(segments, info)
        else:
            raise

    os.makedirs(args.output_dir, exist_ok=True)
    stem = os.path.splitext(os.path.basename(args.audio))[0]
    output_path = os.path.join(args.output_dir, stem + ".vtt")
    write_vtt(segment_list, output_path)
    print(f"Transcribed ({info.language}, p={info.language_probability:.2f}) -> {output_path}")


if __name__ == "__main__":
    main()
