import hashlib
import json
import threading
from collections.abc import Iterator
from pathlib import Path

import numpy as np
import onnxruntime as ort
from misaki import en, espeak

from paasiv.tts.base import TTSModel

MAX_PHONEMES = 510
_WATERFALL = ("!.?…", ":;", ",—")
_BUMPS = (")", "”")


def _ps(tokens: list) -> str:
    return "".join(t.phonemes + (" " if t.whitespace else "") for t in tokens).strip()


def _cut(tokens: list, next_count: int) -> int:
    for marks in _WATERFALL:
        z = next((i for i in reversed(range(len(tokens))) if tokens[i].phonemes in marks), None)
        if z is None:
            continue
        z += 1
        if z < len(tokens) and tokens[z].phonemes in _BUMPS:
            z += 1
        if next_count - len(_ps(tokens[:z])) <= MAX_PHONEMES:
            return z
    return len(tokens)


def chunk_phonemes(tokens: list) -> Iterator[str]:
    tks, count = [], 0
    for t in tokens:
        t.phonemes = t.phonemes or ""
        nxt = t.phonemes + (" " if t.whitespace else "")
        if count + len(nxt.rstrip()) > MAX_PHONEMES:
            z = _cut(tks, count + len(nxt.rstrip()))
            yield _ps(tks[:z])
            tks = tks[z:]
            count = len(_ps(tks))
            if not tks:
                nxt = nxt.lstrip()
        tks.append(t)
        count += len(nxt)
    if tks:
        yield _ps(tks)


class KokoroOnnxTTS(TTSModel):
    engine = "kokoro"
    sample_rate = 24000
    max_chars_per_request = 1000

    def __init__(self, model_dir: str, voices: list[str], threads: int) -> None:
        root = Path(model_dir)
        manifest = json.loads((root / "manifest.json").read_text())
        self.weights_commit = manifest["weights_commit"]
        self._vocab: dict[str, int] = manifest["vocab"]
        self._styles, self._digests = {}, {}
        for v in voices:
            path = root / "voices" / f"{v}.npy"
            if path.is_file():
                self._digests[v] = hashlib.sha256(path.read_bytes()).hexdigest()
                self._styles[v] = np.load(path)
        if not self._styles:
            raise RuntimeError(f"no exported voices in {root}; run paasiv-export")
        self._voices = list(self._styles)
        so = ort.SessionOptions()
        so.intra_op_num_threads = threads
        so.inter_op_num_threads = 1
        so.enable_cpu_mem_arena = False
        so.graph_optimization_level = ort.GraphOptimizationLevel.ORT_ENABLE_ALL
        cpu = ["CPUExecutionProvider"]
        self._front = ort.InferenceSession(str(root / "front.onnx"), so, providers=cpu)
        self._back = ort.InferenceSession(str(root / "decoder.onnx"), so, providers=cpu)
        self._g2p: dict[str, en.G2P] = {}
        self._lock = threading.Lock()

    @property
    def name(self) -> str:
        return "kokoro-82m"

    def voices(self) -> list[str]:
        return self._voices

    def voice_digest(self, voice: str) -> str:
        return self._digests[voice]

    def _g2p_for(self, lang: str) -> en.G2P:
        with self._lock:
            if lang not in self._g2p:
                british = lang == "b"
                self._g2p[lang] = en.G2P(
                    trf=False, british=british,
                    fallback=espeak.EspeakFallback(british=british), unk="",
                )
            return self._g2p[lang]

    def _infer(self, ps: str, voice: str, speed: float) -> np.ndarray:
        ids = [0, *(i for p in ps if (i := self._vocab.get(p)) is not None), 0]
        style = self._styles[voice][len(ps) - 1]
        dur, d, t_en = self._front.run(None, {
            "input_ids": np.array([ids], dtype=np.int64),
            "style": style,
            "speed": np.array([speed], dtype=np.float32),
        })
        idx = np.repeat(np.arange(len(ids)), dur)
        audio, = self._back.run(None, {"en": d[:, :, idx], "asr": t_en[:, :, idx], "style": style})
        return audio.astype(np.float32, copy=False)

    def iter_synthesize(self, text: str, voice: str, speed: float) -> Iterator[np.ndarray]:
        g2p = self._g2p_for(voice[0])
        for segment in text.strip().split("\n"):
            if not segment.strip():
                continue
            _, tokens = g2p(segment)
            for ps in chunk_phonemes(tokens):
                if ps:
                    yield self._infer(ps[:MAX_PHONEMES], voice, speed)
