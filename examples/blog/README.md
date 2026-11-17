# Test blog

Three static posts with the badge, served by nginx on its own Cloudflare quick tunnel, so
the PagePlayer server can fetch them from a public domain.

1. `make up-tunnel`, then `make blog`. It prints the blog's URL.
2. Sign up at the public URL's `/app/`; with `SIGNUP_MODE=approval`, activate the account
   in the console.
3. Add a site with the blog's host (`something.trycloudflare.com`) as its domain.
4. Put its site key in `.env` as `BLOG_SITE_KEY=pk_...` and run `make blog` again.
5. In `/app/`, press "Check my page" with a post's URL, e.g. `https://<blog>/posts/sourdough`.
6. Open the post and press "Listen to this article".

nginx fills in the badge tag when it serves a page: `__BADGE_SRC__` becomes the public
URL's `/badge.js` and `__SITE_KEY__` becomes `BLOG_SITE_KEY`. Run `make blog` again
whenever the public URL changes. `make blog-down` stops it and drops the blog's URL, so
the site's domain has to be changed after that.
