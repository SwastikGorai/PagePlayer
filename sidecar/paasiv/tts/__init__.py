from __future__ import annotations

from collections.abc import Callable
from typing import TYPE_CHECKING

from paasiv.tts.base import SynthesisResult, TTSModel

if TYPE_CHECKING:
    from paasiv.config import Settings


def _build_chatterbox(settings: Settings) -> TTSModel:
    from paasiv.tts.providers.chatterbox import ChatterboxTTS

    return ChatterboxTTS(
        device=settings.chatterbox_device, nano=settings.chatterbox_nano
    )


def _build_kokoro(settings: Settings) -> TTSModel:
    from paasiv.tts.providers.kokoro import KokoroTTS

    return KokoroTTS(voices=list(settings.kokoro_voices))


PROVIDERS: dict[str, Callable[[Settings], TTSModel]] = {
    "chatterbox": _build_chatterbox,
    "kokoro": _build_kokoro,
}


class TTSFactory:
    @staticmethod
    def create(settings: Settings) -> TTSModel:
        return PROVIDERS[settings.provider](settings)


__all__ = ["PROVIDERS", "SynthesisResult", "TTSFactory", "TTSModel"]
