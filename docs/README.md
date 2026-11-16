# PagePlayer documentation

The [README](../README.md) at the root says what PagePlayer is and how to start it. These
pages cover the rest.

| Page | What it covers |
|---|---|
| [How it works](how-it-works.md) | The path from a click to audio: the queue, the worker, caching, playback, the feed |
| [API](api.md) | Every route, who may call it, and on which port |
| [Configuration](configuration.md) | Every environment variable and its default |
| [Commands](commands.md) | The `podcastd` commands and the `make` targets |
| [Accounts and plans](accounts-and-plans.md) | Running it for other people: signups, plans, the console, domain checks, mail |
| [Hosting](hosting.md) | Your own domains with HTTPS, backups, quick tunnels for testing |
| [Development](development.md) | Code layout, tests, migrations |

Each part also has its own page next to its code:

- [The badge](../web/badge/README.md): attributes, styling, Content-Security-Policy
- [The TTS sidecar](../sidecar/README.md): engines, weights, its HTTP interface
- [The landing site](../web/site/README.md)
- [The test blog](../examples/blog/README.md)
