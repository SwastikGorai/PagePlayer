// One entry per site setting and dashboard action: labels and hints for the
// forms, limits and prose for the Docs tab. Field limits come from validate()
// in internal/service/sites.go; the actions are ids other views put on their
// headings and buttons.
const HOSTNAME = /^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$/i;

export const SETTINGS = {
  name: {
    tab: 'install', label: 'Name', atCreate: true, hint: 'Shown to you and used as the podcast title until you set one.',
    what: 'Names the site in the dashboard and titles the podcast feed until you set a feed title.',
    how: 'Use the publication’s name. You choose it when you add the site and cannot change it in this dashboard.',
    example: 'My Blog',
  },
  slug: {
    tab: 'install', label: 'Short name', atCreate: true, limits: { pattern: '[a-z0-9]([a-z0-9]|-){0,62}' },
    hint: 'Lowercase letters, digits and dashes. It becomes the feed address and cannot be changed.',
    what: 'Fixes the address of the podcast feed, which is always /feed/{short name}.xml.',
    how: 'Choose it once and keep it short. It is set when you add the site and cannot be changed afterwards: podcast apps hold on to the feed address.',
    example: 'my-blog', limit: 'Up to 63 characters: lowercase letters, digits and dashes.',
  },
  domains: {
    tab: 'install', label: 'Domains, one per line', limits: { max: 10 },
    hint: 'A new domain must be verified. A domain you remove must be verified again if you add it back.',
    what: 'Lists the hostnames the badge may play on. Audio is made only for pages on these domains.',
    how: 'Write one bare hostname per line, without https://. A domain you add stays unverified until you confirm it on the Install tab, and a domain you remove must be verified again if you add it back.',
    example: 'blog.example.com', limit: 'Up to 10 domains.',
    validate: (list) => list.length > 10 ? 'A site can have at most 10 domains.'
      : list.some((d) => !HOSTNAME.test(d)) ? 'Use bare hostnames, such as blog.example.com.' : '',
  },
  content_selector: {
    tab: 'content', label: 'Article selector',
    hint: 'A CSS selector for the article body, such as article .post-body. Leave empty to detect it.',
    what: 'A CSS selector for the element that holds the article. Empty means the server finds the article itself.',
    how: 'Leave it on Automatic while the server picks the right block. To set it yourself, check a real article on the Content tab and press “Pick the article” in the result, then click the article’s text: choosing one of the selectors offered sets it. You can also type one under Advanced setup and watch what it matches.',
    example: 'article .post-body',
  },
  exclude_selectors: {
    tab: 'content', label: 'Selectors to leave out, one per line',
    what: 'Elements matching these CSS selectors are cut from the article before it is read aloud.',
    how: 'Press “Leave something out” under the checked page and click the share buttons, captions or newsletter forms that should not be read; each click offers selectors to add, and picking keeps going until you stop it. Typing them one per line under Advanced setup works the same way, with what each matches outlined on the page.',
    example: '.share-buttons\n.related-posts',
  },
  sitemap_url: {
    tab: 'content', label: 'Sitemap address',
    hint: 'On a verified domain. Used to prepare audio before visitors arrive.',
    what: 'Points at your sitemap so audio for new articles is prepared before anyone presses play.',
    how: 'Give the address of a sitemap on one of the site’s verified domains. “Read the sitemap now” below then queues new and changed articles at low priority.',
    example: 'https://blog.example.com/sitemap.xml',
  },
  engine: {
    tab: 'voice', label: 'Engine',
    what: 'Chooses the speech engine that narrates every article on the site.',
    how: 'New sites start on kokoro. Changing the engine re-makes the audio of every article the next time it is asked for, which counts against the character quota; your plan may limit the engines.',
    example: 'kokoro',
  },
  voice: {
    tab: 'voice', label: 'Voice', hint: 'Leave empty for the engine default.',
    what: 'Chooses the narrator’s voice within the engine.',
    how: 'Leave it empty for the engine’s default. The list follows the engine chosen above it, so an engine change refills the voices at once.',
    example: 'af_heart',
  },
  speed: {
    tab: 'voice', label: 'Speed', limits: { min: 0.25, max: 4 },
    hint: '1 is normal. Between 0.25 and 4.',
    what: 'Sets how fast the narrator reads. 1 is normal speed.',
    how: 'Stay close to 1; a little slower suits dense articles. Changing it re-makes the audio of every article the next time it is asked for.',
    example: '1.25', limit: 'Between 0.25 and 4.',
  },
  feed_title: {
    tab: 'feed', label: 'Title', limits: { maxLength: 255 },
    what: 'Titles the podcast feed, shown as the show’s name in podcast apps.',
    how: 'Leave it empty to use the site’s name. Give the feed its own title when it should present differently from the site.',
    example: 'My Blog, read aloud', limit: 'Up to 255 characters.',
  },
  feed_description: {
    tab: 'feed', label: 'Description', limits: { maxLength: 4000 },
    what: 'Describes the show in podcast apps.',
    how: 'One or two sentences on what a listener gets. Apple Podcasts and Spotify require one.',
    example: 'Every article from My Blog, narrated for listeners in a hurry.', limit: 'Up to 4000 characters.',
  },
  feed_author: {
    tab: 'feed', label: 'Author',
    what: 'Names the author podcast apps show for the show.',
    how: 'Use the publication or the person behind it. Leave empty for none.',
    example: 'Jane Doe, My Blog',
  },
  feed_image_url: {
    tab: 'feed', label: 'Artwork address', hint: 'A square JPEG or PNG, 1400 to 3000 pixels on each side.',
    what: 'The cover artwork podcast apps show for the show.',
    how: 'Upload a square JPEG or PNG with the button beside the address, or host one anywhere and paste its address. Uploaded artwork is stored with the audio, so it cannot break if another host moves it. The server checks the shape and size either way.',
    example: 'https://blog.example.com/cover.jpg', limit: 'Square JPEG or PNG, 1400 to 3000 pixels on each side, uploads up to 3 MB, compressed to about 512 KB; linked images should already be under 512 KB.',
  },
  feed_category: {
    tab: 'feed', label: 'Category',
    what: 'Files the show under one of Apple Podcasts’ categories, which Spotify and other apps also read.',
    how: 'Pick the closest category, or a subcategory such as News > Tech News. Apple rejects shows with no category or with one outside its list.',
    example: 'News > Tech News', limit: 'One of Apple Podcasts’ categories.',
  },
  feed_language: {
    tab: 'feed', label: 'Language', hint: 'A code such as en or en-us. Empty means en.',
    what: 'Tells podcast apps which language the show is in.',
    how: 'Use the language the articles are written in, as a lowercase code.',
    example: 'en-us', limit: 'A code such as en, en-us or pt-br.',
  },
  feed_owner_name: {
    tab: 'feed', label: 'Owner name', limits: { maxLength: 255 },
    what: 'The name the feed carries as the show’s owner.',
    how: 'Leave it empty to use the feed title.',
    example: 'Jane Doe', limit: 'Up to 255 characters.',
  },
  feed_owner_email: {
    tab: 'feed', label: 'Owner email',
    what: 'The contact address in the feed’s owner tag. Spotify sends its ownership code here, and the feed is locked to it so other hosts cannot import the show without the owner.',
    how: 'Use an address that can receive mail about the podcast. Apple and Spotify need it before they list the show. It must be a plain address, with no name in front of it.',
    example: 'podcast@example.com',
  },
  feed_copyright: {
    tab: 'feed', label: 'Copyright', limits: { maxLength: 255 },
    what: 'The copyright line podcast apps show for the show.',
    how: 'Leave it empty for none.',
    example: '© 2026 My Blog', limit: 'Up to 255 characters.',
  },
  feed_explicit: {
    tab: 'feed', label: 'Contains explicit content',
    what: 'Marks the show and every episode as explicit in podcast apps.',
    how: 'Turn it on when articles contain strong language, so apps can warn or filter.',
  },
  feed_block: {
    tab: 'feed', label: 'Hide from podcast directories',
    what: 'Asks Apple Podcasts and other directories to stop listing the show.',
    how: 'Turn it on to pull the show from directories while the feed keeps working for current subscribers.',
  },
  feed_new_url: {
    tab: 'feed', label: 'Moved to address',
    what: 'Tells podcast apps the show has moved to another feed, so subscribers follow it.',
    how: 'Only set this when you move the show to another host. Apps switch to the new address and stop using this one.',
    example: 'https://feeds.example.com/my-show.xml',
  },
  status: {
    tab: 'danger', label: 'State', operator: true,
    what: 'Suspends or reactivates the site. A suspended site makes no new audio and its feed stops being served.',
    how: 'Suspend to switch a site off without deleting it; audio already made stays. Set it back to active to resume.',
  },
  quota_chars_per_day: {
    tab: 'danger', label: 'Characters per day', operator: true, limits: { min: 0 }, hint: '0 means no daily cap.',
    what: 'Caps how many characters this site may synthesize in one day. Past the cap, new articles are refused until the next day.',
    how: 'Leave 0 for no cap. Set a number to keep one busy site from occupying the voice engines all day.',
    limit: '0 or more; 0 means no daily cap.',
  },
  max_new_posts_per_day: {
    tab: 'danger', label: 'New posts per day', operator: true, limits: { min: 0 },
    hint: '0 uses the default. Applies to sites that belong to no account; an account’s plan sets it otherwise.',
    what: 'Caps how many new articles this site may start per day.',
    how: 'Leave 0 to use the server default. Only sites that belong to no account take this value; an account’s plan sets it otherwise.',
    limit: '0 or more; 0 uses the server default.',
  },
};

export const ACTIONS = {
  badge: {
    tab: 'install', label: 'Add the badge', anchor: 'a-badge',
    what: 'The play button on your pages: one script tag that offers an audio version of the article.',
    how: 'Copy the tag shown on the Install tab and paste it into the HTML of every article page, where the button should appear. Attributes such as data-label and data-target move or relabel it.',
  },
  'verify-domain': {
    tab: 'install', label: 'Verify a domain', anchor: 'a-verify',
    what: 'Confirms you control a domain, which the badge needs before it may play on it.',
    how: 'Put the badge tag in the HTML of one page on the domain, then check that page’s address here. The server fetches the page and looks for the tag with your site key; a tag a tag manager injects at runtime is not seen.',
  },
  'publish-hook': {
    tab: 'install', label: 'Publish hook', anchor: 'a-publish-hook',
    what: 'A call your publishing system makes when an article is published or edited, so the audio is ready before the first visitor.',
    how: 'POST the article’s address to the revalidate endpoint with the site secret as the Bearer token. The Install tab shows a ready-made command. Or press Refresh audio beside the article on the Articles tab.',
  },
  prewarm: {
    tab: 'content', label: 'Read the sitemap now', anchor: 'a-prewarm',
    what: 'Reads the sitemap now and queues every new or changed article at low priority.',
    how: 'Set the sitemap address first. Articles that already have current audio are skipped, the day’s new-post cap applies, and the answer reports how many were queued with an estimate.',
  },
  'feed-address': {
    tab: 'feed', label: 'Feed address', anchor: 'a-feed-address',
    what: 'The address podcast apps subscribe to, at /feed/{short name}.xml.',
    how: 'Give it to podcast apps and directories as the feed URL. It follows from the short name, which never changes.',
  },
  'rotate-keys': {
    tab: 'danger', label: 'Make new keys', anchor: 'a-rotate-keys',
    what: 'Replaces the site’s public key and its secret.',
    how: 'Use it when the secret may have leaked. The badge tag on your pages and the publish hook stop working until you update them; the new secret is shown once.',
  },
  'delete-site': {
    tab: 'danger', label: 'Delete site', anchor: 'a-delete-site',
    what: 'Deletes the site with its audio, its articles, its jobs and its podcast feed.',
    how: 'This cannot be undone; you confirm by typing the site’s short name. The characters the site used this month stay counted on its account.',
  },
};

export function setting(name, extra) {
  const s = SETTINGS[name];
  if (!s) throw new Error(`unknown setting: ${name}`);
  const out = { name, label: s.label, hint: s.hint, ...s.limits };
  if (s.validate) out.validate = s.validate;
  for (const [key, value] of Object.entries(extra || {})) if (value !== undefined) out[key] = value;
  return out;
}

export function anchor(name) {
  if (SETTINGS[name]) return `f-${name}`;
  const a = ACTIONS[name];
  return a ? a.anchor : null;
}

export function allDocs() {
  return [...Object.entries(SETTINGS), ...Object.entries(ACTIONS)].map(([name, s]) => ({
    name, tab: s.tab, label: s.label, anchor: anchor(name),
    operator: Boolean(s.operator), atCreate: Boolean(s.atCreate), what: s.what, how: s.how, example: s.example, limit: s.limit,
  }));
}
