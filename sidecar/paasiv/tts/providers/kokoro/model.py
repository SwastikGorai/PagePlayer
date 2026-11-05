import hashlib
import threading
from collections.abc import Iterator
from pathlib import Path

import numpy as np
from huggingface_hub import try_to_load_from_cache
from kokoro import KModel, KPipeline

from paasiv.tts.base import TTSModel
from paasiv.tts.providers.kokoro.fetch import REPO_ID, WEIGHTS_FILE


class KokoroTTS(TTSModel):
    engine = "kokoro"
    sample_rate = 24000
    max_chars_per_request = 1000

    def __init__(self, voices: list[str]) -> None:
        self._digests = {}
        for v in voices:
            path = try_to_load_from_cache(REPO_ID, f"voices/{v}.pt")
            if isinstance(path, str):
                self._digests[v] = hashlib.sha256(Path(path).read_bytes()).hexdigest()
        if not self._digests:
            raise RuntimeError("no cached voices; run paasiv-fetch")
        self._voices = list(self._digests)
        self._model = KModel(repo_id=REPO_ID).to("cpu").eval()
        self.weights_commit = Path(try_to_load_from_cache(REPO_ID, WEIGHTS_FILE)).parent.name
        self._pipelines: dict[str, KPipeline] = {}
        self._lock = threading.Lock()

    @property
    def name(self) -> str:
        return "kokoro-82m"

    def voices(self) -> list[str]:
        return self._voices

    def voice_digest(self, voice: str) -> str:
        return self._digests[voice]

    def iter_synthesize(
        self, text: str, voice: str, speed: float
    ) -> Iterator[np.ndarray]:
        lang = voice[0]
        with self._lock:
            if lang not in self._pipelines:
                self._pipelines[lang] = KPipeline(
                    lang_code=lang, repo_id=REPO_ID, model=self._model
                )
        for _, _, audio in self._pipelines[lang](text, voice=voice, speed=speed):
            if audio is not None:
                yield np.asarray(audio, dtype=np.float32)
