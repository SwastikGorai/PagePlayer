import logging


def main() -> None:
    from paasiv.config import Settings
    from paasiv.server import SpeechServer

    logging.basicConfig(
        level=logging.INFO, format="%(asctime)s %(levelname)s %(name)s: %(message)s"
    )
    SpeechServer(Settings.from_env()).run()
