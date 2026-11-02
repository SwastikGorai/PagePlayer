import os

from chatterbox.tts_turbo import ChatterboxTurboTTS

from paasiv.tts.base import SynthesisResult, TTSModel

_TRUE_VALUES = {"1", "true", "yes", "on"}


class ChatterboxTTS(TTSModel):
    def __init__(self) -> None:
        device = os.getenv("CHATTERBOX_DEVICE", "cpu")
        nano = os.getenv("CHATTERBOX_NANO", "true").strip().lower() in _TRUE_VALUES
        self._model = ChatterboxTurboTTS.from_pretrained(device=device, nano=nano)
        self._name = f"chatterbox-{'nano' if nano else 'turbo'}"

    @property
    def name(self) -> str:
        return self._name

    def synthesize(self, text: str) -> SynthesisResult:
        wav = self._model.generate(text)  # torch float32, shape (1, samples)
        return SynthesisResult(audio=wav.squeeze(0).numpy(), sample_rate=self._model.sr)
