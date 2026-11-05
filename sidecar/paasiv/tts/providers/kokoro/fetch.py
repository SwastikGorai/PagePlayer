from huggingface_hub import snapshot_download, try_to_load_from_cache

REPO_ID = "hexgrad/Kokoro-82M"
WEIGHTS_FILE = "kokoro-v1_0.pth"


def required_files(voices: list[str]) -> list[str]:
    return ["config.json", WEIGHTS_FILE, *(f"voices/{v}.pt" for v in voices)]


def missing_files(files: list[str]) -> list[str]:
    return [f for f in files if not isinstance(try_to_load_from_cache(REPO_ID, f), str)]


def fetch(voices: list[str]) -> list[str]:
    files = required_files(voices)
    todo = missing_files(files)
    if not todo:
        return []
    snapshot_download(REPO_ID, allow_patterns=files)
    if still := missing_files(files):
        raise RuntimeError(f"still missing after download: {still}")
    return todo
