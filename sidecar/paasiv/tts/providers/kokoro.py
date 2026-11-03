import threading
from collections.abc import Iterator

import numpy as np
from kokoro import KModel, KPipeline

from paasiv.tts.base import TTSModel

REPO_ID = "hexgrad/Kokoro-82M"


class KokoroTTS(TTSModel):
    engine = "kokoro"
    sample_rate = 24000
    max_chars_per_request = 1000

    def __init__(self, voices: list[str]) -> None:
        self._voices = voices
        self._model = KModel(repo_id=REPO_ID).to("cpu").eval()
        self._pipelines: dict[
            str, KPipeline
        ] = {}  # one G2P pipeline per language, sharing one model
        self._lock = threading.Lock()

    @property
    def name(self) -> str:
        return "kokoro-82m"

    def voices(self) -> list[str]:
        return self._voices

    def iter_synthesize(
        self, text: str, voice: str, speed: float
    ) -> Iterator[np.ndarray]:
        lang = voice[0]
        with self._lock:
            if lang not in self._pipelines:
                self._pipelines[lang] = KPipeline(
                    lang_code=lang, repo_id=REPO_ID, model=self._model
                )
        # Yields per pipeline chunk (newline or phoneme-length split); this is the cancellation granularity.
        for _, _, audio in self._pipelines[lang](text, voice=voice, speed=speed):
            if audio is not None:
                yield np.asarray(audio, dtype=np.float32)
