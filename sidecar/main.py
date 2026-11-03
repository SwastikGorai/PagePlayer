import soundfile as sf

from paasiv.config import Settings
from paasiv.tts import TTSFactory

TEXT = (
    "Hi there, Sarah here from MochaFone calling you back, "
    "have you got one minute to chat about the billing issue?"
)


def main() -> None:
    model = TTSFactory.create(Settings.from_env())
    print(f"Synthesizing with {model.name} (voice {model.default_voice}) ...")
    result = model.synthesize(TEXT)
    sf.write("output.wav", result.audio, result.sample_rate)
    print(
        f"Wrote output.wav ({result.sample_rate} Hz, {len(result.audio) / result.sample_rate:.1f}s)"
    )


if __name__ == "__main__":
    main()
