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


PROVIDERS: dict[str, Callable[[Settings], TTSModel]] = {
    "chatterbox": _build_chatterbox,
    "kokoro": _build_kokoro,
}


def _fetch_kokoro() -> list[str]:
    from paasiv.config import kokoro_voices_from_env
    from paasiv.tts.providers.kokoro.fetch import fetch

    return fetch(list(kokoro_voices_from_env()))


FETCHERS: dict[str, Callable[[], list[str]]] = {
    "kokoro": _fetch_kokoro,
}


class TTSFactory:
    @staticmethod
    def create(settings: Settings) -> TTSModel:
        return PROVIDERS[settings.provider](settings)


__all__ = ["FETCHERS", "PROVIDERS", "SynthesisResult", "TTSFactory", "TTSModel"]
