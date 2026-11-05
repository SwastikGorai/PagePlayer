from collections.abc import Iterator
from pathlib import Path

import numpy as np
from chatterbox.tts_turbo import NANO_REPO_ID, REPO_ID, ChatterboxTurboTTS
from huggingface_hub import snapshot_download

from paasiv.tts.base import TTSModel


class ChatterboxTTS(TTSModel):
    engine = "chatterbox"
    max_chars_per_request = 300
    supports_speed = False

    def __init__(self, device: str, nano: bool) -> None:
        self._model = ChatterboxTurboTTS.from_pretrained(device=device, nano=nano)
        self._name = f"chatterbox-{'nano' if nano else 'turbo'}"
        self.sample_rate = self._model.sr
        repo = NANO_REPO_ID if nano else REPO_ID
        path = snapshot_download(repo, local_files_only=True, allow_patterns="*.json")
        self.weights_commit = Path(path).name

    @property
    def name(self) -> str:
        return self._name

    def voices(self) -> list[str]:
        return ["default"]

    def voice_digest(self, voice: str) -> str:
        return "default"

    def iter_synthesize(
        self, text: str, voice: str, speed: float
    ) -> Iterator[np.ndarray]:
        wav = self._model.generate(text)
        yield wav.squeeze(0).numpy()
