const root = document.documentElement;
const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
const darkQuery = window.matchMedia("(prefers-color-scheme: dark)");

function isDark() {
  const chosen = root.dataset.theme;
  return chosen ? chosen === "dark" : darkQuery.matches;
}

function escapeHtml(text) {
  return text.replace(/[&<>"]/g, (ch) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[ch]);
}

/* theme */
const shotImg = document.getElementById("shot-img");
let currentShot = "issues";

function setShot(name) {
  currentShot = name;
  const src = `screenshots/${name}-${isDark() ? "dark" : "light"}.webp`;
  if (shotImg.getAttribute("src") === src) return;
  shotImg.classList.add("fading");
  const next = new Image();
  next.onload = next.onerror = () => {
    shotImg.src = src;
    shotImg.classList.remove("fading");
  };
  next.src = src;
}

document.getElementById("theme-toggle").addEventListener("click", () => {
  root.dataset.theme = isDark() ? "light" : "dark";
  try { localStorage.setItem("theme", root.dataset.theme); } catch {}
  setShot(currentShot);
});
darkQuery.addEventListener("change", () => setShot(currentShot));

/* screenshot tabs + tilt on scroll */
const shotAlts = {
  "issues": "All issues across projects, with 14-day trends",
  "issue-detail": "Issue detail: stack trace, breadcrumbs, events over time and affected users",
  "project-keys": "Project ingest key with its DSN and the SDK snippet",
  "mcp": "API access tab: personal tokens and MCP client setup",
};

function bindTabs(container, attr, onSelect) {
  const tabs = [...container.querySelectorAll(`[${attr}]`)];
  tabs.forEach((tab) => tab.addEventListener("click", () => {
    tabs.forEach((t) => t.setAttribute("aria-selected", String(t === tab)));
    onSelect(tab.getAttribute(attr));
  }));
}

bindTabs(document.querySelector(".shot-tabs"), "data-shot", (name) => {
  shotImg.alt = shotAlts[name];
  setShot(name);
});
setShot("issues");

const shotFrame = document.querySelector(".shot-frame");
if (!reducedMotion) {
  const updateTilt = () => {
    const rect = shotFrame.getBoundingClientRect();
    const progress = Math.min(1, Math.max(0, 1 - (rect.top - window.innerHeight * 0.15) / (window.innerHeight * 0.75)));
    shotFrame.style.setProperty("--tilt", `${(1 - progress) * 14}deg`);
    shotFrame.style.setProperty("--scale", String(0.94 + progress * 0.06));
  };
  window.addEventListener("scroll", updateTilt, { passive: true });
  updateTilt();
}

/* reveal on scroll */
const revealObserver = new IntersectionObserver((entries) => {
  entries.forEach((entry) => {
    if (entry.isIntersecting) {
      entry.target.classList.add("in");
      revealObserver.unobserve(entry.target);
    }
  });
}, { threshold: 0.12 });
document.querySelectorAll(".reveal").forEach((el) => revealObserver.observe(el));

/* card spotlight */
document.querySelectorAll(".spot").forEach((card) => {
  card.addEventListener("pointermove", (e) => {
    const rect = card.getBoundingClientRect();
    card.style.setProperty("--mx", `${e.clientX - rect.left}px`);
    card.style.setProperty("--my", `${e.clientY - rect.top}px`);
  });
});

/* scrubbing demo */
document.querySelectorAll("[data-scrub]").forEach((el) => {
  const original = el.textContent;
  const card = el.closest(".card");
  card.addEventListener("mouseenter", () => { el.textContent = "[Filtered]"; el.classList.add("filtered"); });
  card.addEventListener("mouseleave", () => { el.textContent = original; el.classList.remove("filtered"); });
});

/* live grouping demo */
const errorKinds = [
  { title: "TypeError: Cannot read properties of undefined (reading 'price')", where: "CartSummary.tsx:42", level: "error", project: "storefront" },
  { title: "ConnectionResetError: [Errno 104] Connection reset by peer", where: "payments/client.py:118", level: "error", project: "payments" },
  { title: "ActiveRecord::RecordNotFound: Couldn't find Order", where: "orders_controller.rb:23", level: "warning", project: "backoffice" },
  { title: "panic: runtime error: index out of range [3] with length 3", where: "ingest/batch.go:77", level: "error", project: "gateway" },
  { title: "java.lang.IllegalStateException: Fragment not attached", where: "CheckoutFragment.kt:91", level: "error", project: "android" },
  { title: "Slow request: GET /api/catalog took 4.2s", where: "catalog/views.py:33", level: "info", project: "storefront" },
];
const weights = [6, 3, 2, 2, 2, 1];
const environments = ["production", "production", "staging"];
const releases = ["web@5.8.2", "web@5.8.3", "api@2.14.0"];

const streamEl = document.getElementById("stream");
const issuesEl = document.getElementById("issues");
const evCountEl = document.getElementById("ev-count");
const isCountEl = document.getElementById("is-count");
const liveEl = document.querySelector(".live");
const pauseBtn = document.getElementById("live-pause");
const groups = new Map();
let eventCount = 0;
let paused = false;

function pickKind() {
  const total = weights.reduce((a, b) => a + b, 0);
  let r = Math.random() * total;
  for (let i = 0; i < weights.length; i++) {
    r -= weights[i];
    if (r < 0) return i;
  }
  return 0;
}

function shortId() {
  return Math.random().toString(16).slice(2, 10);
}

function renderSpark(group) {
  return group.buckets.map((v) => {
    const max = Math.max(...group.buckets, 1);
    return `<i style="height:${Math.max(8, (v / max) * 100)}%"></i>`;
  }).join("");
}

function emit() {
  if (paused) return;
  const index = pickKind();
  const kind = errorKinds[index];
  eventCount++;

  const item = document.createElement("li");
  item.innerHTML = `<span class="lvl lvl-${kind.level}">${kind.level}</span>${escapeHtml(shortId())} · ${escapeHtml(environments[eventCount % 3])} · ${escapeHtml(releases[eventCount % 3])}`;
  streamEl.prepend(item);
  while (streamEl.children.length > 9) streamEl.lastElementChild.remove();

  let group = groups.get(index);
  if (!group) {
    group = { count: 0, buckets: Array(12).fill(0), el: document.createElement("li") };
    groups.set(index, group);
    issuesEl.append(group.el);
  }
  group.count++;
  group.buckets[group.buckets.length - 1]++;
  group.el.innerHTML = `
    <span class="issue-title" title="${escapeHtml(kind.title)}">${escapeHtml(kind.title)}</span>
    <span class="issue-count">${group.count}</span>
    <span class="issue-meta">${escapeHtml(kind.project)} · ${escapeHtml(kind.where)}</span>
    <span class="issue-spark">${renderSpark(group)}</span>`;
  group.el.classList.remove("hit");
  void group.el.offsetWidth;
  group.el.classList.add("hit");
  setTimeout(() => group.el.classList.remove("hit"), 700);

  [...groups.values()]
    .sort((a, b) => b.count - a.count)
    .forEach((g) => issuesEl.append(g.el));

  evCountEl.textContent = String(eventCount);
  isCountEl.textContent = String(groups.size);
}

setInterval(() => {
  if (paused) return;
  groups.forEach((g) => { g.buckets.shift(); g.buckets.push(0); });
}, 4000);

function scheduleEmit() {
  emit();
  setTimeout(scheduleEmit, 500 + Math.random() * 900);
}

pauseBtn.addEventListener("click", () => {
  paused = !paused;
  pauseBtn.textContent = paused ? "Resume" : "Pause";
  liveEl.classList.toggle("paused", paused);
});

if (reducedMotion) {
  for (let i = 0; i < 14; i++) emit();
  paused = true;
  pauseBtn.textContent = "Resume";
  liveEl.classList.add("paused");
}
scheduleEmit();

/* SDK snippets */
const dsn = "https://<key>@faultline.example.com/1";
const snippets = {
  js: `<span class="k">import</span> * <span class="k">as</span> Sentry <span class="k">from</span> <span class="s">"@sentry/browser"</span>;

Sentry.init({
  <span class="hl">dsn: <span class="s">"${dsn}"</span></span>,
});`,
  python: `<span class="k">import</span> sentry_sdk

sentry_sdk.init(
    <span class="hl">dsn=<span class="s">"${dsn}"</span></span>,
)`,
  go: `<span class="k">import</span> <span class="s">"github.com/getsentry/sentry-go"</span>

err := sentry.Init(sentry.ClientOptions{
	<span class="hl">Dsn: <span class="s">"${dsn}"</span></span>,
})
<span class="k">if</span> err != <span class="k">nil</span> {
	log.Fatalf(<span class="s">"sentry.Init: %s"</span>, err)
}
<span class="k">defer</span> sentry.Flush(2 * time.Second)`,
  ruby: `<span class="c"># Gemfile: gem "sentry-ruby"</span>

Sentry.init <span class="k">do</span> |config|
  <span class="hl">config.dsn = <span class="s">"${dsn}"</span></span>
<span class="k">end</span>`,
  android: `<span class="c">&lt;!-- AndroidManifest.xml, inside &lt;application&gt; --&gt;</span>
&lt;meta-data
    android:name=<span class="s">"io.sentry.dsn"</span>
    <span class="hl">android:value=<span class="s">"${dsn}"</span></span> /&gt;`,
};
const sdkCode = document.getElementById("sdk-code");
function showSdk(name) {
  sdkCode.innerHTML = snippets[name].replaceAll("<key>", "&lt;key&gt;");
}
bindTabs(document.querySelector(".code-tabs"), "data-sdk", showSdk);
showSdk("js");

/* copy buttons */
document.querySelectorAll(".copy-btn").forEach((btn) => {
  btn.addEventListener("click", async () => {
    const text = document.getElementById(btn.dataset.copyTarget).textContent;
    try {
      await navigator.clipboard.writeText(text);
      btn.textContent = "Copied";
    } catch {
      btn.textContent = "Press ⌘C";
    }
    setTimeout(() => { btn.textContent = "Copy"; }, 1600);
  });
});

/* MCP terminal */
const termEl = document.getElementById("mcp-term");
const script = [
  ["p", "> "], ["", "Why is checkout failing in production?\n\n"],
  ["t", "⏺ faultline · search_issues(status: unresolved, environment: production)\n"],
  ["o", "  ⎿ 3 issues · top: #17 TypeError in CartSummary (55 events, 50 users)\n\n"],
  ["t", "⏺ faultline · get_issue(id: 17)\n"],
  ["o", "  ⎿ regression in web@5.8.2 · stack trace · 4 breadcrumbs\n\n"],
  ["", "The cart total reads "], ["p", "item.price"], ["", " before the\n"],
  ["", "pricing request resolves. Since web@5.8.2 the\n"],
  ["", "summary renders on /checkout too. I'll guard the\n"],
  ["", "lookup in CartSummary.tsx:42 and add a test.\n"],
];

function renderTerm(chars) {
  let left = chars;
  let html = "";
  for (const [cls, text] of script) {
    if (left <= 0) break;
    const part = escapeHtml(text.slice(0, left));
    html += cls ? `<span class="${cls}">${part}</span>` : part;
    left -= text.length;
  }
  return html;
}

const totalChars = script.reduce((n, [, t]) => n + t.length, 0);
let typed = 0;
let typing = false;
function typeStep() {
  typed = Math.min(totalChars, typed + 2);
  termEl.innerHTML = renderTerm(typed) + '<span class="caret"></span>';
  if (typed < totalChars) {
    setTimeout(typeStep, 18);
  } else {
    setTimeout(() => { typed = 0; typeStep(); }, 6000);
  }
}

if (reducedMotion) {
  termEl.innerHTML = renderTerm(totalChars);
} else {
  new IntersectionObserver((entries, obs) => {
    if (entries[0].isIntersecting && !typing) {
      typing = true;
      typeStep();
      obs.disconnect();
    }
  }, { threshold: 0.3 }).observe(termEl);
}

/* self-hosted Sentry stack */
const moreSentryServices = [
  "smtp", "snuba-outcomes-consumer", "snuba-outcomes-accepted-consumer", "snuba-outcomes-billing-consumer",
  "snuba-group-attributes-consumer", "snuba-replacer", "snuba-subscription-consumer-events",
  "snuba-transactions-consumer", "snuba-replays-consumer", "snuba-issue-occurrence-consumer",
  "snuba-metrics-consumer", "snuba-subscription-consumer-transactions", "snuba-subscription-consumer-metrics",
  "snuba-profiling-profiles-consumer", "snuba-profiling-functions-consumer", "snuba-profiling-profile-chunks-consumer",
  "snuba-eap-items-consumer", "snuba-subscription-consumer-eap-items", "symbolicator-cleanup",
  "attachments-consumer", "post-process-forwarder-errors", "transactions-consumer", "metrics-consumer",
  "ingest-occurrences", "ingest-monitors", "ingest-feedback-events", "process-spans", "monitors-clock-tick",
  "monitors-clock-tasks", "uptime-results", "post-process-forwarder-transactions",
  "post-process-forwarder-issue-platform", "sentry-cleanup", "taskscheduler", "launchpad-taskworker",
];
const stackMore = document.getElementById("stack-more");
stackMore.textContent = `+${moreSentryServices.length} more`;
stackMore.addEventListener("click", () => {
  const holder = stackMore.parentElement;
  moreSentryServices.forEach((name, i) => {
    const li = document.createElement("li");
    li.className = "extra";
    li.style.animationDelay = `${i * 18}ms`;
    li.textContent = name;
    holder.before(li);
  });
  holder.remove();
});
