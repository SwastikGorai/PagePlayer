from collections.abc import Iterator

import numpy as np
from chatterbox.tts_turbo import ChatterboxTurboTTS

from paasiv.tts.base import TTSModel


class ChatterboxTTS(TTSModel):
    engine = "chatterbox"
    max_chars_per_request = 300
    supports_speed = False

    def __init__(self, device: str, nano: bool) -> None:
        self._model = ChatterboxTurboTTS.from_pretrained(device=device, nano=nano)
        self._name = f"chatterbox-{'nano' if nano else 'turbo'}"
        self.sample_rate = self._model.sr

    @property
    def name(self) -> str:
        return self._name

    def voices(self) -> list[str]:
        return [
            "default"
        ]  # built-in conditionals only; reference-clip voices are not supported yet

    def iter_synthesize(
        self, text: str, voice: str, speed: float
    ) -> Iterator[np.ndarray]:
        # One generate() call: a request cannot be cancelled midway, so the Go side keeps requests short.
        wav = self._model.generate(text)  # torch float32, shape (1, samples)
        yield wav.squeeze(0).numpy()
