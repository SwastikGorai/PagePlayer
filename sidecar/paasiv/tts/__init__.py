from __future__ import annotations

from collections.abc import Callable
from typing import TYPE_CHECKING

from paasiv.tts.base import SynthesisResult, TTSModel

if TYPE_CHECKING:
    from paasiv.config import Settings


def _build_chatterbox(settings: Settings) -> TTSModel:
    from paasiv.tts.providers.chatterbox.model import ChatterboxTTS

    return ChatterboxTTS(
        device=settings.chatterbox_device, nano=settings.chatterbox_nano
    )


def _build_kokoro(settings: Settings) -> TTSModel:
    from paasiv.tts.providers.kokoro.model import KokoroTTS

    return KokoroTTS(voices=list(settings.kokoro_voices))


def _build_kokoro_onnx(settings: Settings) -> TTSModel:
    from paasiv.config import kokoro_onnx_dir
    from paasiv.tts.providers.kokoro_onnx.model import KokoroOnnxTTS

    return KokoroOnnxTTS(
        kokoro_onnx_dir(), voices=list(settings.kokoro_voices), threads=settings.threads
    )


PROVIDERS: dict[str, Callable[[Settings], TTSModel]] = {
    "chatterbox": _build_chatterbox,
    "kokoro": _build_kokoro,
    "kokoro-onnx": _build_kokoro_onnx,
}


def _fetch_kokoro() -> list[str]:
    from paasiv.config import kokoro_voices_from_env
    from paasiv.tts.providers.kokoro.fetch import fetch

    return fetch(list(kokoro_voices_from_env()))


def _fetch_kokoro_onnx() -> list[str]:
    import json
    from pathlib import Path

    from paasiv.config import kokoro_onnx_dir, kokoro_voices_from_env

    voices = list(kokoro_voices_from_env())
    manifest = Path(kokoro_onnx_dir()) / "manifest.json"
    if manifest.is_file() and set(voices) <= set(json.loads(manifest.read_text())["voices"]):
        return []
    from paasiv.tts.providers.kokoro_onnx.export import ensure

    return ensure(kokoro_onnx_dir(), voices)


FETCHERS: dict[str, Callable[[], list[str]]] = {
    "kokoro": _fetch_kokoro,
    "kokoro-onnx": _fetch_kokoro_onnx,
}


class TTSFactory:
    @staticmethod
    def create(settings: Settings) -> TTSModel:
        return PROVIDERS[settings.provider](settings)


__all__ = ["FETCHERS", "PROVIDERS", "SynthesisResult", "TTSFactory", "TTSModel"]
