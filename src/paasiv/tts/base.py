from abc import ABC, abstractmethod
from dataclasses import dataclass

import numpy as np


@dataclass(frozen=True)
class SynthesisResult:
    """Mono float32 audio in [-1, 1] plus its sample rate."""

    audio: np.ndarray
    sample_rate: int


class TTSModel(ABC):
    @property
    @abstractmethod
    def name(self) -> str: ...

    @abstractmethod
    def synthesize(self, text: str) -> SynthesisResult: ...
