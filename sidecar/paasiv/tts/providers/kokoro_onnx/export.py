import json
import sys
import types
from pathlib import Path

import numpy as np
import torch
from huggingface_hub import try_to_load_from_cache
from kokoro import KModel, istftnet

from paasiv.config import kokoro_onnx_dir, kokoro_voices_from_env
from paasiv.tts.providers.kokoro.fetch import REPO_ID, WEIGHTS_FILE, fetch

EXPORT_VERSION = 1
_M = 2147483647


def _uniform(n: int, salt: int) -> torch.Tensor:
    u = (torch.arange(n, dtype=torch.int64) * 48271 + 11 + salt) % _M
    u = (u * u + 7) % _M
    u = (u * u + 13 + salt) % _M
    return u.to(torch.float32) / _M


def _randn_like(t: torch.Tensor) -> torch.Tensor:
    n = t.numel()
    g = sum(_uniform(n, k * 7919) for k in range(4))
    return ((g - 2.0) * 1.7320508).reshape(t.shape).to(t.dtype)


def _rand(*shape, device=None) -> torch.Tensor:
    return _uniform(int(np.prod(shape)), 104729).reshape(shape)


class _DeterministicTorch(types.ModuleType):
    def __getattr__(self, name):
        return getattr(torch, name)


det = _DeterministicTorch("torch")
det.rand = _rand
det.randn_like = _randn_like


class Front(torch.nn.Module):
    def __init__(self, m: KModel):
        super().__init__()
        self.m = m

    def forward(self, input_ids, style, speed):
        m = self.m
        lengths = torch.full((1,), input_ids.shape[1], dtype=torch.long)
        mask = torch.zeros_like(input_ids, dtype=torch.bool)
        bert = m.bert(input_ids, attention_mask=torch.ones_like(input_ids, dtype=torch.int32))
        d_en = m.bert_encoder(bert).transpose(-1, -2)
        s = style[:, 128:]
        d = m.predictor.text_encoder(d_en, s, lengths, mask)
        x, _ = m.predictor.lstm(d)
        dur = torch.sigmoid(m.predictor.duration_proj(x)).sum(-1) / speed
        pred_dur = torch.round(dur).clamp(min=1).long().squeeze(0)
        t_en = m.text_encoder(input_ids, lengths, mask)
        return pred_dur, d.transpose(-1, -2), t_en


class Back(torch.nn.Module):
    def __init__(self, m: KModel):
        super().__init__()
        self.m = m

    def forward(self, en, asr, style):
        f0, n = self.m.predictor.F0Ntrain(en, style[:, 128:])
        return self.m.decoder(asr, f0, n, style[:, :128]).squeeze()


def _commit() -> str:
    return f"{Path(try_to_load_from_cache(REPO_ID, WEIGHTS_FILE)).parent.name}-onnx{EXPORT_VERSION}"


def ensure(out: str, voices: list[str]) -> list[str]:
    fetch(voices)
    manifest = Path(out) / "manifest.json"
    if manifest.is_file():
        m = json.loads(manifest.read_text())
        if m["weights_commit"] == _commit() and set(voices) <= set(m["voices"]):
            return []
    export(Path(out), voices)
    return ["front.onnx", "decoder.onnx", *(f"voices/{v}.npy" for v in voices)]


def export(out: Path, voices: list[str]) -> None:
    manifest = out / "manifest.json"
    manifest.unlink(missing_ok=True)
    out.mkdir(parents=True, exist_ok=True)
    (out / "voices").mkdir(exist_ok=True)
    istftnet.torch = det
    m = KModel(repo_id=REPO_ID, disable_complex=True).eval()
    L, F = 40, 120
    ids = torch.randint(1, 100, (1, L))
    style = torch.randn(1, 256)
    kw = {"opset_version": 17, "dynamo": False}
    with torch.no_grad():
        torch.onnx.export(
            Front(m), (ids, style, torch.ones(1)), out / "front.onnx",
            input_names=["input_ids", "style", "speed"],
            output_names=["pred_dur", "d", "t_en"],
            dynamic_axes={"input_ids": {1: "L"}, "pred_dur": {0: "L"}, "d": {2: "L"}, "t_en": {2: "L"}},
            **kw,
        )
        torch.onnx.export(
            Back(m), (torch.randn(1, 640, F), torch.randn(1, 512, F), style), out / "decoder.onnx",
            input_names=["en", "asr", "style"], output_names=["audio"],
            dynamic_axes={"en": {2: "F"}, "asr": {2: "F"}, "audio": {0: "S"}},
            **kw,
        )
    for v in voices:
        pack = torch.load(try_to_load_from_cache(REPO_ID, f"voices/{v}.pt"), weights_only=True)
        np.save(out / "voices" / f"{v}.npy", pack.numpy().astype(np.float32))
    manifest.write_text(json.dumps({
        "weights_commit": _commit(),
        "vocab": m.vocab,
        "voices": voices,
    }))


def main() -> int:
    out = sys.argv[1] if len(sys.argv) > 1 else kokoro_onnx_dir()
    written = ensure(out, list(kokoro_voices_from_env()))
    print(f"paasiv-export: {out}: {'exported' if written else 'up to date'}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
