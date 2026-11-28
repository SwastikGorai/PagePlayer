# Test blog

Three static posts with the badge, served by nginx on its own Cloudflare quick tunnel, so
the PagePlayer server can fetch them from a public domain.

1. `make up-tunnel`, then `make blog`. It prints the blog's URL. If the app is already public
   another way, give its address instead: `make blog PAGEPLAYER_URL=https://your-app.example.com`.
   Without either, `make blog` stops, because the badge would have no address that other
   networks can reach.
2. Sign up at the public URL's `/app/`; with `SIGNUP_MODE=approval`, activate the account
   in the console.
3. Add a site with the blog's host (`something.trycloudflare.com`) as its domain.
4. Put its site key in `.env` as `BLOG_SITE_KEY=pk_...` and run `make blog` again.
5. In `/app/`, press "Check my page" with a post's URL, e.g. `https://<blog>/posts/sourdough`.
6. Open the post and press "Listen to this article".

## Try the podcast feed

Each post carries an `article:published_time`, so its episode has a real date in the feed.

1. Make audio for all three posts by pressing "Listen to this article" on each one.
2. On the Feed tab, set the artwork. Either click the artwork in the preview and upload
   `examples/blog/site/cover.png` (1400 × 1400 RGB), or paste `https://<blog>/cover.png`
   into the artwork address to test the fetch check.
3. Pick a category such as `Society & Culture > Personal Journals` and give an owner email.
   The "Not ready for Apple Podcasts or Spotify" note goes away once artwork, category and
   owner email are set.
4. Open `<public URL>/feed/<slug>.xml`, or paste it into a validator such as
   [Podbase](https://podba.se/validate/) or [Cast Feed Validator](https://castfeedvalidator.com/).
   Quick tunnel URLs change on every restart, so don't submit them to Apple or Spotify.

nginx fills in the badge tag when it serves a page: `__BADGE_SRC__` becomes the public
URL's `/badge.js` and `__SITE_KEY__` becomes `BLOG_SITE_KEY`. Run `make blog` again
whenever the public URL changes. `make blog-down` stops it and drops the blog's URL, so
the site's domain has to be changed after that.
