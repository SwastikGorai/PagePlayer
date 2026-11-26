import os
from types import SimpleNamespace

import numpy as np
import pytest

from paasiv.tts.providers.kokoro_onnx.model import MAX_PHONEMES, KokoroOnnxTTS, chunk_phonemes


def tok(ps, ws=True):
    return SimpleNamespace(phonemes=ps, whitespace=ws)


def test_short_text_is_one_chunk():
    assert list(chunk_phonemes([tok("hɛlˈO"), tok("wˈɜɹld", False), tok(".", False)])) == ["hɛlˈO wˈɜɹld."]


def test_long_text_splits_at_sentence_end_under_limit():
    words = [tok("a" * 9) for _ in range(30)] + [tok(".")] + [tok("b" * 9) for _ in range(30)]
    chunks = list(chunk_phonemes(words))
    assert len(chunks) == 2
    assert chunks[0].endswith(".")
    assert all(len(c) <= MAX_PHONEMES for c in chunks)


def test_missing_phonemes_are_empty():
    assert list(chunk_phonemes([tok(None)])) == [""]


ONNX_DIR = os.getenv("KOKORO_ONNX_TEST_DIR")


@pytest.mark.skipif(not ONNX_DIR, reason="set KOKORO_ONNX_TEST_DIR to an exported model dir")
def test_synthesis_is_deterministic():
    m = KokoroOnnxTTS(ONNX_DIR, ["af_heart"], threads=2)
    a = m.synthesize("Hello there. This is a test.", "af_heart").audio
    b = m.synthesize("Hello there. This is a test.", "af_heart").audio
    assert len(a) > 24000 // 2 and np.array_equal(a, b)
