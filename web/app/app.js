const $ = (id) => document.getElementById(id);

export async function api(method, path, body, fetchFn = fetch) {
  const res = await fetchFn(path, {
    method,
    credentials: "same-origin",
    headers: body ? { "Content-Type": "application/json" } : {},
    body: body ? JSON.stringify(body) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw Object.assign(new Error(data.error || res.statusText), { status: res.status });
  return data;
}

export function snippet(origin, siteKey) {
  return `<script async src="${origin}/badge.js" data-site-key="${siteKey}"></script>`;
}

function say(text) {
  $("message").textContent = text;
}

async function show() {
  let me;
  try {
    me = await api("GET", "/v1/me");
  } catch (err) {
    $("dashboard").hidden = true;
    $("auth").hidden = false;
    if (err.status !== 401) say(err.message);
    return;
  }
  $("auth").hidden = true;
  $("dashboard").hidden = false;
  $("who").textContent = me.status === "active" ? me.email : `${me.email} (account ${me.status})`;
  const sites = await api("GET", "/v1/me/sites");
  $("sites").replaceChildren(...sites.map(siteItem));
}

function siteItem(site) {
  const li = document.createElement("li");
  const verified = site.domains.length ? site.domains.join(", ") : "no verified domain yet";
  li.append(`${site.name}: ${verified}, key ${site.site_key}, feed /feed/${site.slug}.xml`);
  for (const domain of site.pending_domains) {
    const form = document.createElement("form");
    const label = document.createElement("label");
    const input = Object.assign(document.createElement("input"), { name: "url", type: "url", required: true, value: `https://${domain}/` });
    const button = Object.assign(document.createElement("button"), { textContent: "Check my page" });
    label.append(`${domain} is not verified. A page on it that has the badge:`, input);
    form.append(label, button);
    form.addEventListener("submit", async (event) => {
      event.preventDefault();
      say("");
      try {
        await api("POST", `/v1/me/sites/${site.id}/verify-domain`, { url: input.value });
        await show();
      } catch (err) {
        say(err.message);
      }
    });
    li.append(form);
  }
  return li;
}

function start() {
  $("auth").addEventListener("submit", async (event) => {
    event.preventDefault();
    const form = new FormData(event.target);
    say("");
    try {
      await api("POST", `/v1/auth/${event.submitter.value}`, { email: form.get("email"), password: form.get("password") });
      await show();
    } catch (err) {
      say(err.message);
    }
  });

  $("logout").addEventListener("click", async () => {
    await api("POST", "/v1/auth/logout").catch(() => {});
    $("created").hidden = true;
    await show();
  });

  $("create").addEventListener("submit", async (event) => {
    event.preventDefault();
    const form = new FormData(event.target);
    say("");
    try {
      const site = await api("POST", "/v1/me/sites", {
        slug: form.get("slug"), name: form.get("name"), domains: [form.get("domain")],
      });
      $("snippet").textContent = snippet(location.origin, site.site_key);
      $("secret").textContent = site.secret;
      $("created").hidden = false;
      event.target.reset();
      await show();
    } catch (err) {
      say(err.message);
    }
  });

  show();
}

if (typeof document !== "undefined") start();
