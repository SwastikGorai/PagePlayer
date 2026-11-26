import os
from dataclasses import dataclass

from paasiv.tts import PROVIDERS

_TRUE_VALUES = {"1", "true", "yes", "on"}
DEFAULT_KOKORO_VOICES = ("af_heart", "af_bella", "am_michael", "bf_emma", "bm_george")


@dataclass(frozen=True)
class Settings:
    threads: int
    provider: str = "kokoro"
    max_concurrency: int = 1
    queue_size: int = 2
    max_chars: int | None = None
    drain_seconds: int = 110
    kokoro_voices: tuple[str, ...] = DEFAULT_KOKORO_VOICES
    chatterbox_device: str = "cpu"
    chatterbox_nano: bool = True

    @classmethod
    def from_env(cls) -> "Settings":
        threads = _int("OMP_NUM_THREADS", None, 1)
        if threads is None:
            raise SystemExit(
                "OMP_NUM_THREADS must be set; keep replicas x threads <= physical cores"
            )

        provider = os.getenv("TTS_PROVIDER", "kokoro").strip().lower()
        if provider not in PROVIDERS:
            raise SystemExit(
                f"TTS_PROVIDER must be one of {sorted(PROVIDERS)}, got {provider!r}"
            )

        voices = kokoro_voices_from_env()

        return cls(
            threads=threads,
            provider=provider,
            max_concurrency=_int("TTS_MAX_CONCURRENCY", 1, 1),
            queue_size=_int("TTS_QUEUE_SIZE", 2, 0),
            max_chars=_int("TTS_MAX_CHARS", None, 1),
            drain_seconds=_int("TTS_DRAIN_SECONDS", 110, 1),
            kokoro_voices=voices,
            chatterbox_device=os.getenv("CHATTERBOX_DEVICE", "cpu"),
            chatterbox_nano=os.getenv("CHATTERBOX_NANO", "true").strip().lower()
            in _TRUE_VALUES,
        )


def kokoro_onnx_dir() -> str:
    return os.getenv("KOKORO_ONNX_DIR") or os.path.join(
        os.getenv("HF_HOME") or os.path.expanduser("~/.cache/huggingface"), "kokoro-onnx"
    )


def kokoro_voices_from_env() -> tuple[str, ...]:
    raw = os.getenv("KOKORO_VOICES") or ",".join(DEFAULT_KOKORO_VOICES)
    voices = tuple(v.strip() for v in raw.split(",") if v.strip())
    if not voices or any(v[0] not in "ab" for v in voices):
        raise SystemExit(
            f"KOKORO_VOICES must list English (a*/b*) voices, got {list(voices)}"
        )
    return voices


def _int(name: str, default: int | None, minimum: int) -> int | None:
    raw = os.getenv(name, "").strip()
    if not raw:
        return default
    if not raw.isdigit() or int(raw) < minimum:
        raise SystemExit(f"{name} must be an integer >= {minimum}, got {raw!r}")
    return int(raw)
