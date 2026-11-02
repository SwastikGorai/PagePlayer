import os
from collections.abc import Callable

from paasiv.tts.base import SynthesisResult, TTSModel

PROVIDER_ENV_VAR = "TTS_PROVIDER"
DEFAULT_PROVIDER = "chatterbox"


def _build_chatterbox() -> TTSModel:
    from paasiv.tts.providers.chatterbox import ChatterboxTTS

    return ChatterboxTTS()


def _build_kokoro() -> TTSModel:
    from paasiv.tts.providers.kokoro import KokoroTTS

    return KokoroTTS()


_PROVIDERS: dict[str, Callable[[], TTSModel]] = {
    "chatterbox": _build_chatterbox,
    "kokoro": _build_kokoro,
}


class TTSFactory:
    @staticmethod
    def create(provider: str | None = None) -> TTSModel:
        selected = (provider or os.getenv(PROVIDER_ENV_VAR) or DEFAULT_PROVIDER).strip().lower()
        builder = _PROVIDERS.get(selected)
        if builder is None:
            known = ", ".join(sorted(_PROVIDERS))
            raise ValueError(f"Unknown TTS provider {selected!r}. Known providers: {known}")
        return builder()


__all__ = ["SynthesisResult", "TTSFactory", "TTSModel"]
