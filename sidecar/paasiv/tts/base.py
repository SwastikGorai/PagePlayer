from abc import ABC, abstractmethod
from collections.abc import Iterator
from dataclasses import dataclass

import numpy as np


@dataclass(frozen=True)
class SynthesisResult:
    audio: np.ndarray
    sample_rate: int


class TTSModel(ABC):
    engine: str
    sample_rate: int
    max_chars_per_request: int
    supports_speed = True
    weights_commit: str

    @property
    @abstractmethod
    def name(self) -> str: ...

    @abstractmethod
    def voices(self) -> list[str]: ...

    @abstractmethod
    def voice_digest(self, voice: str) -> str: ...

    @property
    def default_voice(self) -> str:
        return self.voices()[0]

    @abstractmethod
    def iter_synthesize(
        self, text: str, voice: str, speed: float
    ) -> Iterator[np.ndarray]: ...

    def synthesize(
        self, text: str, voice: str | None = None, speed: float = 1.0
    ) -> SynthesisResult:
        chunks = list(self.iter_synthesize(text, voice or self.default_voice, speed))
        if not chunks:
            raise ValueError(f"{self.name} produced no audio for text: {text!r}")
        return SynthesisResult(
            audio=np.concatenate(chunks), sample_rate=self.sample_rate
        )
