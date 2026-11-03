from abc import ABC, abstractmethod
from collections.abc import Iterator
from dataclasses import dataclass

import numpy as np


@dataclass(frozen=True)
class SynthesisResult:
    """Mono float32 audio in [-1, 1] plus its sample rate."""

    audio: np.ndarray
    sample_rate: int


class TTSModel(ABC):
    """One loaded engine. Voice and speed are per request."""

    engine: str
    sample_rate: int
    max_chars_per_request: int
    supports_speed = True

    @property
    @abstractmethod
    def name(self) -> str: ...

    @abstractmethod
    def voices(self) -> list[str]:
        """Accepted voices; the first is the default."""

    @property
    def default_voice(self) -> str:
        return self.voices()[0]

    @abstractmethod
    def iter_synthesize(
        self, text: str, voice: str, speed: float
    ) -> Iterator[np.ndarray]:
        """Yield mono float32 chunks; callers cancel by stopping between yields."""

    def synthesize(
        self, text: str, voice: str | None = None, speed: float = 1.0
    ) -> SynthesisResult:
        chunks = list(self.iter_synthesize(text, voice or self.default_voice, speed))
        if not chunks:
            raise ValueError(f"{self.name} produced no audio for text: {text!r}")
        return SynthesisResult(
            audio=np.concatenate(chunks), sample_rate=self.sample_rate
        )
