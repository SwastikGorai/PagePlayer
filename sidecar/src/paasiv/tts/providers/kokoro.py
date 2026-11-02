import os

import numpy as np
from kokoro import KPipeline

from paasiv.tts.base import SynthesisResult, TTSModel

SAMPLE_RATE = 24000


class KokoroTTS(TTSModel):
    def __init__(self) -> None:
        lang_code = os.getenv("KOKORO_LANG_CODE", "a")
        self._voice = os.getenv("KOKORO_VOICE", "af_heart")
        self._speed = float(os.getenv("KOKORO_SPEED", "1.0"))
        self._pipeline = KPipeline(lang_code=lang_code)

    @property
    def name(self) -> str:
        return "kokoro-82m"

    def synthesize(self, text: str) -> SynthesisResult:
        chunks = [
            np.asarray(audio, dtype=np.float32)
            for _, _, audio in self._pipeline(text, voice=self._voice, speed=self._speed)
        ]
        if not chunks:
            raise ValueError(f"Kokoro produced no audio for text: {text!r}")
        audio = chunks[0] if len(chunks) == 1 else np.concatenate(chunks)
        return SynthesisResult(audio=audio, sample_rate=SAMPLE_RATE)
