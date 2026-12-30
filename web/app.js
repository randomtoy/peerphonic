const state = {
  authorization: sessionStorage.getItem("peerphonic.authorization") || "",
  activePage: sessionStorage.getItem("peerphonic.activePage") || "overview",
  refreshTimer: 0,
  session: null,
  downloadSamples: new Map(),
};

const elements = {
  loginPanel: document.querySelector("#login-panel"),
  dashboard: document.querySelector("#dashboard"),
  loginForm: document.querySelector("#login-form"),
  loginError: document.querySelector("#login-error"),
  username: document.querySelector("#username"),
  password: document.querySelector("#password"),
  connection: document.querySelector("#connection-state"),
  refresh: document.querySelector("#refresh"),
  logout: document.querySelector("#logout"),
  summary: document.querySelector("#summary"),
  magnetForm: document.querySelector("#magnet-form"),
  magnetURI: document.querySelector("#magnet-uri"),
  torrentForm: document.querySelector("#torrent-form"),
  torrentFile: document.querySelector("#torrent-file"),
  importMessage: document.querySelector("#import-message"),
  imports: document.querySelector("#imports"),
  importActionMessage: document.querySelector("#import-action-message"),
  importCount: document.querySelector("#import-count"),
  userForm: document.querySelector("#user-form"),
  newUsername: document.querySelector("#new-username"),
  newPassword: document.querySelector("#new-password"),
  newUserRole: document.querySelector("#new-user-role"),
  userMessage: document.querySelector("#user-message"),
  users: document.querySelector("#users"),
  userCount: document.querySelector("#user-count"),
  downloads: document.querySelector("#downloads"),
  downloadCount: document.querySelector("#download-count"),
  activitySummary: document.querySelector("#activity-summary"),
  transfers: document.querySelector("#transfers"),
  transferCount: document.querySelector("#transfer-count"),
  sources: document.querySelector("#sources"),
  sourceCount: document.querySelector("#source-count"),
  scanButton: document.querySelector("#scan-now"),
  scanState: document.querySelector("#scan-state"),
  scanSummary: document.querySelector("#scan-summary"),
  scanHistory: document.querySelector("#scan-history"),
  transferSettingsForm: document.querySelector("#transfer-settings-form"),
  downloadLimit: document.querySelector("#download-limit"),
  uploadLimit: document.querySelector("#upload-limit"),
  transferSettingsSummary: document.querySelector("#transfer-settings-summary"),
  transferSettingsMessage: document.querySelector("#transfer-settings-message"),
  soulseekState: document.querySelector("#soulseek-state"),
  soulseekIndicator: document.querySelector("#soulseek-indicator"),
  soulseekMessage: document.querySelector("#soulseek-message"),
  soulseekConfigured: document.querySelector("#soulseek-configured"),
  soulseekReachable: document.querySelector("#soulseek-reachable"),
  soulseekAuthenticated: document.querySelector("#soulseek-authenticated"),
  soulseekSearchForm: document.querySelector("#soulseek-search-form"),
  soulseekQuery: document.querySelector("#soulseek-query"),
  soulseekLimit: document.querySelector("#soulseek-limit"),
  soulseekSearchMessage: document.querySelector("#soulseek-search-message"),
  soulseekSearchResults: document.querySelector("#soulseek-search-results"),
  soulseekSearchCount: document.querySelector("#search-result-count"),
  updatedAt: document.querySelector("#updated-at"),
  addSourceSection: document.querySelector("#add-source-section"),
  downloadsSection: document.querySelector("#downloads-section"),
  prefetchSection: document.querySelector("#prefetch-section"),
  prefetchForm: document.querySelector("#prefetch-form"),
  prefetchType: document.querySelector("#prefetch-type"),
  prefetchID: document.querySelector("#prefetch-id"),
  prefetchPinned: document.querySelector("#prefetch-pinned"),
  prefetchMessage: document.querySelector("#prefetch-message"),
  unpinTrack: document.querySelector("#unpin-track"),
  auditEntries: document.querySelector("#audit-entries"),
  auditCount: document.querySelector("#audit-count"),
  usersSection: document.querySelector("#users-section"),
  artistAliasForm: document.querySelector("#artist-alias-form"),
  artistAliasSource: document.querySelector("#artist-alias-source"),
  artistAliasTarget: document.querySelector("#artist-alias-target"),
  artistAliases: document.querySelector("#artist-aliases"),
  artistAliasCount: document.querySelector("#artist-alias-count"),
  catalogMessage: document.querySelector("#catalog-message"),
  trackMetadataForm: document.querySelector("#track-metadata-form"),
  metadataTrackID: document.querySelector("#metadata-track-id"),
  transfersSection: document.querySelector("#transfers-section"),
  sourcesSection: document.querySelector("#sources-section"),
  navigation: document.querySelector(".sidebar-nav"),
  navItems: [...document.querySelectorAll("[data-page]")],
  pagePanels: [...document.querySelectorAll("[data-page-panel]")],
  pageEyebrow: document.querySelector("#page-eyebrow"),
  pageTitle: document.querySelector("#page-title"),
  pageDescription: document.querySelector("#page-description"),
  accountAvatar: document.querySelector("#account-avatar"),
  accountName: document.querySelector("#account-name"),
  accountRole: document.querySelector("#account-role"),
};

const permissions = {
  dashboard: "dashboard.access",
  monitoring: "monitoring.view",
  sources: "sources.manage",
  soulseekSearch: "soulseek.search",
  soulseekAdd: "soulseek.add",
  soulseekClient: "soulseek.client-search",
  users: "users.manage",
  catalog: "catalog.manage",
};

const permissionLabels = {
  "dashboard.access": "Dashboard",
  "monitoring.view": "Monitoring",
  "sources.manage": "Sources",
  "soulseek.search": "Soulseek search",
  "soulseek.add": "Add from Soulseek",
  "soulseek.client-search": "Soulseek in music clients",
  "users.manage": "Users",
  "catalog.manage": "Catalog metadata",
};

const pages = {
  overview: {
    eyebrow: "CONTROL ROOM",
    title: "Server overview",
    description: "A quick look at Peerphonic right now.",
  },
  sources: {
    eyebrow: "MUSIC LIBRARY",
    title: "Sources",
    description: "Connect, import and maintain the music available to your clients.",
  },
  activity: {
    eyebrow: "LIVE STATUS",
    title: "Activity",
    description: "See what is moving, what is waiting, and whether peers or seeds are available.",
  },
  search: {
    eyebrow: "REMOTE DISCOVERY",
    title: "Soulseek search",
    description: "Find tracks or review and add a complete album from a connected peer.",
  },
  users: {
    eyebrow: "ACCESS CONTROL",
    title: "Users and permissions",
    description: "Manage accounts and delegate access to individual features.",
  },
  catalog: {
    eyebrow: "CATALOG CURATION",
    title: "Catalog",
    description: "Resolve naming conflicts and correct metadata without touching source files.",
  },
  settings: {
    eyebrow: "SERVER CONFIGURATION",
    title: "Settings",
    description: "Manage indexers and transfer limits without restarting Peerphonic.",
  },
};

const mebibyte = 1024 * 1024;
const activeDownloadStates = new Set(["waiting", "queued", "downloading", "transcoding"]);
const runningDownloadStates = new Set(["downloading", "transcoding"]);
const queuedDownloadStates = new Set(["waiting", "queued"]);
const attentionDownloadStates = new Set(["failed", "cancelled"]);
const audioDownloadExtensions = new Set([
  "aac", "aif", "aiff", "alac", "ape", "flac", "m4a", "m4b", "mp3", "mpc",
  "oga", "ogg", "opus", "wav", "wma", "wv",
]);

function isActiveDownload(item) {
  return activeDownloadStates.has(item.state);
}

function downloadExtension(item) {
  const match = String(item.name || "").toLowerCase().match(/\.([^.]+)$/);
  return match ? match[1] : "";
}

function isAudioDownload(item) {
  return item.provider === "soulseek" || item.provider === "transcode" ||
    audioDownloadExtensions.has(downloadExtension(item));
}

function api(path, options = {}) {
  return fetch(path, {
    ...options,
    headers: { Authorization: state.authorization, ...(options.headers || {}) },
  }).then(async (response) => {
    if (!response.ok) {
      const message = (await response.text()).trim() || `${response.status} ${response.statusText}`;
      const error = new Error(message);
      error.status = response.status;
      throw error;
    }
    return response.status === 204 ? null : response.json();
  });
}

function formatBytes(value = 0, binaryLabels = false) {
  const units = binaryLabels ? ["B", "KiB", "MiB", "GiB", "TiB"] : ["B", "KB", "MB", "GB", "TB"];
  let size = Number(value) || 0;
  let unit = 0;
  while (Math.abs(size) >= 1024 && unit < units.length - 1) {
    size /= 1024;
    unit += 1;
  }
  return `${size.toFixed(unit === 0 || size >= 10 ? 0 : 1)} ${units[unit]}`;
}

function escapeHTML(value) {
  const node = document.createElement("span");
  node.textContent = value == null ? "" : String(value);
  return node.innerHTML;
}

function empty(message) {
  const fragment = document.querySelector("#empty-template").content.cloneNode(true);
  fragment.querySelector("p").textContent = message;
  return fragment;
}

function showDashboard(visible) {
  if (!visible) {
    showDiscoverySettings(false);
    elements.importActionMessage.textContent = "";
    clearDiscovery();
    discovery.form.reset();
    discovery.scopeLoaded = discovery.scopeChanged = false;
  }
  elements.loginPanel.hidden = visible;
  elements.dashboard.hidden = !visible;
  elements.logout.hidden = !visible;
  elements.connection.textContent = visible ? "Connected" : "Not connected";
  elements.connection.classList.toggle("online", visible);
}

function activatePage(requestedPage) {
  const availablePages = elements.navItems.filter((item) => !item.hidden).map((item) => item.dataset.page);
  const page = availablePages.includes(requestedPage) ? requestedPage : "overview";
  const metadata = pages[page];
  state.activePage = page;
  showDiscoverySettings(page === "settings");
  if (page === "sources") loadDiscoveryScope();
  sessionStorage.setItem("peerphonic.activePage", page);
  elements.navItems.forEach((item) => {
    if (item.dataset.page === page) item.setAttribute("aria-current", "page");
    else item.removeAttribute("aria-current");
  });
  elements.pagePanels.forEach((panel) => { panel.hidden = panel.dataset.pagePanel !== page; });
  elements.pageEyebrow.textContent = metadata.eyebrow;
  elements.pageTitle.textContent = metadata.title;
  elements.pageDescription.textContent = metadata.description;
}

function configureNavigation(session) {
  const allowed = new Set(session.permissions || []);
  elements.navItems.forEach((item) => {
    const required = item.dataset.requiredPermission;
    item.hidden = Boolean(required && !allowed.has(required));
  });
  elements.accountName.textContent = session.username;
  elements.accountRole.textContent = session.role === "admin" ? "Administrator" : "User";
  elements.accountAvatar.textContent = (session.username || "?").charAt(0).toUpperCase();
  activatePage(state.activePage);
}

function renderSummary(cache, imports, downloads, transfers, sources, users, session) {
  const allowed = new Set(session.permissions || []);
  const capacity = cache.capacityBytes || 0;
  const utilization = capacity ? Math.round((cache.sizeBytes / capacity) * 100) : 0;
  const activeStreams = transfers.reduce((total, item) => total + (item.activeStreams || 0), 0);
  const activeDownloads = downloads.filter(isActiveDownload).length;
  const activeImports = imports.filter((item) => item.state === "fetching_metadata" || item.state === "scanning").length;
  const metrics = [];
  if (allowed.has(permissions.monitoring)) metrics.push(
    ["Media cache", formatBytes(cache.sizeBytes), "accent", `${utilization}% of capacity`],
    ["Active streams", activeStreams, "", "playing right now"],
    ["Downloads", activeDownloads, "", "currently running"],
  );
  if (allowed.has(permissions.sources)) metrics.push(
    ["Sources", sources.length, "", "torrent libraries"],
    ["Imports", activeImports, "", "currently processing"],
  );
  if (allowed.has(permissions.users)) metrics.push(["Users", users.length, "", "configured accounts"]);
  if (!metrics.length) metrics.push(["Account", session.username, "accent", "dashboard access"]);
  elements.summary.innerHTML = metrics.map(([label, value, kind, detail]) =>
    `<article class="metric ${kind}"><span class="metric-label">${label}</span><strong class="metric-value">${value}</strong><small class="metric-detail">${detail}</small></article>`
  ).join("");
}

function renderUsers(items, session) {
  elements.userCount.textContent = `${items.length} total`;
  elements.users.replaceChildren();
  const canAssign = session.role === "admin";
  elements.newUserRole.disabled = !canAssign;
  elements.users.innerHTML = items.map((item) => {
    const assigned = new Set(item.permissions || []);
    const protectedAccount = item.role === "admin" && !canAssign;
    return `<article class="source-row user-row" data-user="${escapeHTML(item.username)}">
    <div class="source-copy">
      <h3>${escapeHTML(item.username)}</h3>
      <p class="source-meta"><span>${item.role === "admin" ? "Administrator" : "User"}</span></p>
      <div class="permission-list" aria-label="Permissions for ${escapeHTML(item.username)}">
        ${Object.entries(permissionLabels).map(([permission, label]) => `<label class="permission-chip">
          <input type="checkbox" data-permission="${permission}" ${assigned.has(permission) ? "checked" : ""} ${!canAssign || item.role === "admin" ? "disabled" : ""}>
          <span>${label}</span>
        </label>`).join("")}
      </div>
    </div>
    <div class="source-actions">
      <button class="button secondary" data-user-action="password" data-username="${escapeHTML(item.username)}" ${protectedAccount ? "disabled" : ""}>Reset password</button>
      <button class="button danger" data-user-action="delete" data-username="${escapeHTML(item.username)}" ${item.username === session.username || protectedAccount ? "disabled" : ""}>Delete</button>
    </div>
  </article>`;
  }).join("");
}

const scanPendingMessage = "Metadata saved. The library scan will run automatically. See Recent imports for progress.";

function scanWarnings(count) {
  return count ? `${count} scan warning${count === 1 ? "" : "s"}` : "";
}

function renderImports(items) {
  elements.importCount.textContent = `${items.length} total`;
  elements.imports.replaceChildren();
  if (!items.length) {
    elements.imports.append(empty("No imports yet."));
    return;
  }
  elements.imports.innerHTML = items.map((item) => {
    const labels = {
      fetching_metadata: "Fetching metadata",
      scanning: "Scan pending",
      ready: "In catalog",
      failed: "Failed",
    };
    return `<article class="source-row">
      <div class="source-copy">
        <h3>${escapeHTML(item.name || item.sourceId || item.id)}</h3>
        <p class="source-meta">
          ${item.tracks ? `<span>${item.tracks} track${item.tracks === 1 ? "" : "s"}</span>` : ""}
          ${item.warnings ? `<span>${escapeHTML(scanWarnings(item.warnings))}</span>` : ""}
          <span>${escapeHTML(item.provider)}</span>
        </p>
        ${item.error ? `<p class="form-error">${escapeHTML(item.error)}</p>` : ""}
      </div>
      <div class="source-actions">
        <span class="status ${item.state === "failed" ? "failed" : ""}">${escapeHTML(labels[item.state] || item.state)}</span>
      </div>
    </article>`;
  }).join("");
  elements.imports.querySelectorAll(".source-actions").forEach((actions, index) => {
    const button = importAction(items[index]);
    if (button) actions.append(button);
  });
}

function importAction(job, selection) {
  const button = document.createElement("button");
  button.type = "button";
  button.className = selection ? "button primary" : "button secondary";
  const feedback = selection ? preview.feedback : elements.importActionMessage;
  if (job.state === "ready" && job.sourceId) {
    button.textContent = "Open source";
    button.onclick = () => openImportedSource(job.sourceId, selection, feedback);
  } else if (job.state === "failed" && job.retryFrom) {
    button.textContent = job.retryFrom === "scanning" ? "Retry scan" : "Retry metadata fetch";
    button.onclick = () => retryImport(job, selection, button, feedback);
  } else {
    return null;
  }
  return button;
}

async function openImportedSource(sourceId, selection, feedback) {
  const find = () => Array.from(elements.sources.children).find(row => row.dataset.sourceId === sourceId);
  const authorization = state.authorization;
  // The job can finish just after the source list was read.
  if (!find()) await refresh();
  if (authorization !== state.authorization || (selection && selection !== previewSelection)) return;
  const row = find();
  if (!row) {
    feedback.className = "form-message error";
    feedback.textContent = "Source unavailable. Refresh to check whether it is still in the library.";
    return;
  }
  if (selection) closePreview();
  activatePage("sources");
  elements.importActionMessage.textContent = "";
  row.focus({ preventScroll: true });
  row.scrollIntoView({ block: "center" });
}

async function retryImport(job, selection, button, feedback) {
  if (button.disabled) return;
  if (job.retryFrom === "fetching_metadata" &&
      !window.confirm("Request metadata again? Peers can see your server’s IP address.")) return;
  const authorization = state.authorization;
  button.disabled = true;
  feedback.className = "form-message";
  feedback.textContent = "Retrying import…";
  try {
    const item = await api(`/api/v1/imports/${encodeURIComponent(job.id)}/retry`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ updatedAt: job.updatedAt, retryFrom: job.retryFrom }),
    });
    if (authorization !== state.authorization) return;
    if (selection && selection === previewSelection) renderPreviewImport(selection, item);
    if (!selection) feedback.textContent = "";
    refresh();
  } catch (error) {
    if (authorization !== state.authorization) return;
    refresh();
    if (selection && selection !== previewSelection) return;
    button.disabled = false;
    feedback.className = "form-message error";
    feedback.textContent = error.message;
    if (selection && error.status === 409) preview.again.hidden = false;
  }
}

function groupTrackDownloads(items) {
  const rank = { cached: 0, transcoding: 1, downloading: 2, waiting: 3, queued: 4, failed: 5, cancelled: 6, evicted: 7 };
  const groups = new Map();
  items.forEach((item) => {
    const key = `${item.provider || "unknown"}:${item.trackId || item.id}`;
    const group = groups.get(key) || [];
    group.push(item);
    groups.set(key, group);
  });
  return [...groups.values()].map((attempts) => {
    attempts.sort((left, right) =>
      (rank[left.state] ?? 99) - (rank[right.state] ?? 99) ||
      new Date(right.updatedAt || 0) - new Date(left.updatedAt || 0)
    );
    return {
      ...attempts[0],
      attemptCount: attempts.length,
      failedAttempts: attempts.filter((item) => item.state === "failed").length,
    };
  }).sort((left, right) =>
    (rank[left.state] ?? 99) - (rank[right.state] ?? 99) ||
    new Date(right.updatedAt || 0) - new Date(left.updatedAt || 0)
  );
}

function relativeTime(value, now = Date.now()) {
  const timestamp = new Date(value || 0).getTime();
  if (!Number.isFinite(timestamp) || timestamp <= 0) return "unknown";
  const seconds = Math.max(0, Math.round((now - timestamp) / 1000));
  if (seconds < 5) return "just now";
  if (seconds < 60) return `${seconds}s ago`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours}h ago`;
  return `${Math.floor(hours / 24)}d ago`;
}

function sampleDownload(item, now = Date.now()) {
  const previous = state.downloadSamples.get(item.id);
  const active = isActiveDownload(item);
  let rate = 0;
  let lastProgressAt = previous?.lastProgressAt || now;
  if (previous && active) {
    const elapsed = Math.max(1, now - previous.sampledAt);
    const delta = Math.max(0, (Number(item.completedBytes) || 0) - previous.bytes);
    rate = delta * 1000 / elapsed;
    if (delta > 0) lastProgressAt = now;
  }
  state.downloadSamples.set(item.id, {
    bytes: Number(item.completedBytes) || 0,
    sampledAt: now,
    lastProgressAt,
  });
  return { rate, measuring: !previous && active, stalled: active && now - lastProgressAt >= 30_000, lastProgressAt };
}

function downloadNetworkSummary(item, transfer, sample, now) {
  const attempts = item.attemptCount > 1
    ? ` · ${item.attemptCount} source attempts${item.failedAttempts ? `, ${item.failedAttempts} failed` : ""}`
    : "";
  if (item.state === "cached") return `Ready in local cache${attempts}`;
  if (item.state === "failed") return `Source failed${attempts}`;
  if (item.state === "cancelled") return `Download was cancelled${attempts}`;
  if (item.state === "evicted") return `Removed from cache; playback will fetch it again${attempts}`;
  if (sample.stalled) return `No new data since ${relativeTime(sample.lastProgressAt, now)}${attempts}`;
  if (item.provider === "transcode") {
    return item.state === "transcoding"
      ? `Creating a reusable MP3 variant${attempts}`
      : `Preparing the transcoder${attempts}`;
  }
  if (item.provider === "torrent") {
    if (!transfer) return `Connecting to torrent swarm${attempts}`;
    if ((transfer.connectedSeeders || 0) > 0) {
      return `${transfer.connectedSeeders} connected seed${transfer.connectedSeeders === 1 ? "" : "s"} · ${transfer.activePeers || 0}/${transfer.peers || 0} active peers${attempts}`;
    }
    if ((transfer.peers || 0) > 0) return `Peers connected, but no complete seed is available${attempts}`;
    return `No peers connected; waiting for the swarm${attempts}`;
  }
  return `${item.state === "waiting" || item.state === "queued" ? "Waiting for" : "Receiving from"} Soulseek peer ${item.sourceId || "unknown"}${attempts}`;
}

function downloadStateLabel(state) {
  return ({
    waiting: "Waiting",
    queued: "Queued",
    downloading: "Downloading",
    transcoding: "Transcoding",
    cached: "Cached",
    failed: "Failed",
    cancelled: "Cancelled",
    evicted: "Not cached",
  })[state] || state;
}

function downloadActions(item, canManageSources) {
  const canControl = canManageSources && item.provider === "soulseek";
  const canCancel = canControl && ["waiting", "queued", "downloading"].includes(item.state);
  const canRetry = canControl && ["failed", "cancelled", "evicted"].includes(item.state);
  if (!canCancel && !canRetry) return "";
  return `<div class="download-actions">
    ${canCancel ? `<button class="button danger" type="button" data-download-action="cancel" data-download-id="${escapeHTML(item.id)}">Cancel</button>` : ""}
    ${canRetry ? `<button class="button secondary" type="button" data-download-action="retry" data-download-id="${escapeHTML(item.id)}">Retry</button>` : ""}
  </div>`;
}

function renderLiveDownload(item, transfer, canManageSources, now) {
  const percent = item.totalBytes ? Math.min(100, Math.round((item.completedBytes / item.totalBytes) * 100)) : 0;
  const sample = sampleDownload(item, now);
  const active = isActiveDownload(item);
  const speed = !active ? "—" : sample.measuring ? "Measuring…" : sample.rate > 0 ? `${formatBytes(sample.rate)}/s` : "0 B/s";
  const indeterminate = active && !item.totalBytes;
  const providerDetail = item.provider === "torrent"
    ? `${transfer?.activePeers || 0} active peers · ${transfer?.connectedSeeders || 0} connected seeds`
    : item.provider === "transcode" ? "Reusable MP3 variant" : `Peer ${item.sourceId || "unknown"}`;
  const tone = attentionDownloadStates.has(item.state) ? "danger" : sample.stalled ? "warning" : "accent";
  return `<article class="activity-download activity-download-${tone}">
    <div class="activity-download-heading">
      <span class="provider-mark" aria-hidden="true">${item.provider === "torrent" ? "T" : item.provider === "soulseek" ? "S" : "MP3"}</span>
      <div class="activity-download-copy">
        <h3>${escapeHTML(item.name || item.trackId)}</h3>
        <p>${escapeHTML(item.provider || "unknown provider")} · ${escapeHTML(providerDetail)}</p>
      </div>
      <span class="state-chip state-${escapeHTML(item.state)}">${escapeHTML(downloadStateLabel(item.state))}</span>
    </div>
    <div class="progress ${indeterminate ? "indeterminate" : ""}" aria-label="${indeterminate ? "In progress" : `${percent}% complete`}"><span style="width:${indeterminate ? 35 : percent}%"></span></div>
    <p class="download-status-detail ${sample.stalled ? "stalled" : ""}">${escapeHTML(downloadNetworkSummary(item, transfer, sample, now))}</p>
    <div class="activity-download-metrics">
      <span><small>Progress</small><strong>${item.totalBytes ? `${percent}%` : "Preparing"}</strong></span>
      <span><small>Speed</small><strong>${speed}</strong></span>
      <span><small>Cached</small><strong>${formatBytes(item.completedBytes)}${item.totalBytes ? ` / ${formatBytes(item.totalBytes)}` : ""}</strong></span>
      <span><small>Updated</small><strong>${relativeTime(item.updatedAt, now)}</strong></span>
    </div>
    ${item.error ? `<p class="activity-error">${escapeHTML(item.error)}</p>` : ""}
    ${downloadActions(item, canManageSources)}
  </article>`;
}

function renderDownloadHistoryItem(item, canManageSources, now) {
  const failed = attentionDownloadStates.has(item.state);
  return `<article class="activity-history-row">
    <span class="history-kind" aria-hidden="true">♪</span>
    <div class="activity-history-copy">
      <h3>${escapeHTML(item.name || item.trackId)}</h3>
      <p>${escapeHTML(item.provider || "unknown")} · ${formatBytes(item.totalBytes || item.completedBytes)} · updated ${relativeTime(item.updatedAt, now)}</p>
      ${item.error ? `<p class="activity-error">${escapeHTML(item.error)}</p>` : ""}
    </div>
    <span class="state-chip ${failed ? "state-failed" : `state-${escapeHTML(item.state)}`}">${escapeHTML(downloadStateLabel(item.state))}</span>
    ${downloadActions(item, canManageSources)}
  </article>`;
}

function renderSupportingFiles(items, transferBySource, now) {
  const groups = new Map();
  items.forEach((item) => {
    const key = `${item.provider}:${item.sourceId || "unknown"}`;
    const current = groups.get(key) || { provider: item.provider, sourceId: item.sourceId, items: [] };
    current.items.push(item);
    groups.set(key, current);
  });
  return [...groups.values()].map((group) => {
    const transfer = transferBySource.get(`${group.provider}:${group.sourceId}`);
    const bytes = group.items.reduce((total, item) => total + (Number(item.completedBytes) || 0), 0);
    const active = group.items.filter(isActiveDownload).length;
    const failed = group.items.filter((item) => attentionDownloadStates.has(item.state)).length;
    const status = failed ? `${failed} failed` : active ? `${active} active` : "Cached";
    const newest = group.items.reduce((latest, item) =>
      new Date(item.updatedAt || 0) > new Date(latest || 0) ? item.updatedAt : latest, "");
    return `<article class="support-file-row">
      <div><h3>${escapeHTML(transfer?.name || `${group.provider || "Unknown"} source`)}</h3><p>${group.items.length} artwork or metadata files · ${formatBytes(bytes)} · updated ${relativeTime(newest, now)}</p></div>
      <span class="state-chip ${failed ? "state-failed" : "state-cached"}">${escapeHTML(status)}</span>
    </article>`;
  }).join("");
}

function renderActivitySummary(downloads, transfers) {
  const running = downloads.filter((item) => runningDownloadStates.has(item.state)).length;
  const queued = downloads.filter((item) => queuedDownloadStates.has(item.state)).length;
  const attention = downloads.filter((item) => attentionDownloadStates.has(item.state)).length;
  const peers = transfers.reduce((total, item) => total + (Number(item.activePeers) || 0), 0);
  const seeds = transfers.reduce((total, item) => total + (Number(item.connectedSeeders) || 0), 0);
  const streams = transfers.reduce((total, item) => total + (Number(item.activeStreams) || 0), 0);
  const metrics = [
    ["Running", running, running ? "accent" : "", running ? "receiving audio now" : "nothing moving"],
    ["Waiting", queued, queued ? "warning" : "", queued ? "queued for a slot" : "queue is clear"],
    ["Needs attention", attention, attention ? "danger" : "", attention ? "review failed items" : "all healthy"],
    ["Connected peers", peers, "", `${seeds} seeds · ${streams} streams`],
  ];
  elements.activitySummary.innerHTML = metrics.map(([label, value, tone, detail]) => `<article class="activity-stat ${tone}">
    <span>${label}</span><strong>${value}</strong><small>${detail}</small>
  </article>`).join("");
}

function renderDownloads(items, transfers = [], canManageSources = false) {
  const grouped = groupTrackDownloads(items);
  const music = grouped.filter(isAudioDownload);
  const supporting = grouped.filter((item) => !isAudioDownload(item));
  const running = music.filter((item) => runningDownloadStates.has(item.state));
  const queued = music.filter((item) => queuedDownloadStates.has(item.state));
  const attention = music.filter((item) => attentionDownloadStates.has(item.state));
  const history = music.filter((item) => !isActiveDownload(item) && !attentionDownloadStates.has(item.state));
  const transferBySource = new Map(transfers.map((item) => [`${item.provider}:${item.id}`, item]));
  const now = Date.now();
  renderActivitySummary(music, transfers);
  elements.downloadCount.textContent = `${music.length} music · ${supporting.length} support files`;
  const sections = [];
  const addLiveSection = (kind, title, description, sectionItems) => {
    if (!sectionItems.length) return;
    sections.push(`<section class="activity-group activity-group-${kind}">
      <div class="activity-group-heading"><div><h3>${title}</h3><p>${description}</p></div><span>${sectionItems.length}</span></div>
      <div class="activity-download-list">${sectionItems.map((item) => renderLiveDownload(
        item, transferBySource.get(`${item.provider}:${item.sourceId}`), canManageSources, now
      )).join("")}</div>
    </section>`);
  };
  addLiveSection("running", "In progress", "Playback and offline downloads currently receiving data.", running);
  addLiveSection("queued", "Waiting", "Ready to start when a provider or download slot becomes available.", queued);
  addLiveSection("attention", "Needs attention", "Failed or cancelled downloads that may need another source.", attention);
  if (!running.length && !queued.length && !attention.length) {
    sections.push(`<div class="activity-calm"><span aria-hidden="true"></span><div><strong>Everything is quiet</strong><p>No music is downloading or waiting right now.</p></div></div>`);
  }
  if (history.length) {
    sections.push(`<details class="activity-history">
      <summary><span><strong>Music history</strong><small>Completed and evicted audio</small></span><span>${history.length}</span></summary>
      <div class="activity-history-list">${history.map((item) => renderDownloadHistoryItem(item, canManageSources, now)).join("")}</div>
    </details>`);
  }
  if (supporting.length) {
    sections.push(`<details class="activity-history support-history">
      <summary><span><strong>Supporting files</strong><small>Artwork and metadata kept separate from music</small></span><span>${supporting.length}</span></summary>
      <div class="support-file-list">${renderSupportingFiles(supporting, transferBySource, now)}</div>
    </details>`);
  }
  if (!grouped.length) {
    elements.downloads.replaceChildren(empty("Play a torrent or Soulseek track to start caching it in the background."));
  } else {
    elements.downloads.innerHTML = sections.join("");
  }
  const visibleIDs = new Set(grouped.map((item) => item.id));
  [...state.downloadSamples.keys()].forEach((id) => { if (!visibleIDs.has(id)) state.downloadSamples.delete(id); });
}

function renderTransfers(items) {
  elements.transferCount.textContent = `${items.length} source${items.length === 1 ? "" : "s"}`;
  elements.transfers.replaceChildren();
  if (!items.length) {
    elements.transfers.append(empty("No torrent source is connected yet."));
    return;
  }
  const peers = items.reduce((total, item) => total + (Number(item.activePeers) || 0), 0);
  const seeds = items.reduce((total, item) => total + (Number(item.connectedSeeders) || 0), 0);
  const streams = items.reduce((total, item) => total + (Number(item.activeStreams) || 0), 0);
  const uploaded = items.reduce((total, item) => total + (Number(item.uploadedBytes) || 0), 0);
  const sourceRows = items.map((item) => {
    const label = item.activeStreams ? "Streaming" : item.activePeers ? "Connected" : item.seeding ? "Sharing" : "Idle";
    return `<article class="network-source-row">
      <div class="network-source-copy"><span class="network-dot ${item.activePeers || item.activeStreams ? "online" : ""}" aria-hidden="true"></span><div><h3>${escapeHTML(item.name || item.id)}</h3><p>${formatBytes(item.completedBytes)} cached locally · ${formatBytes(item.totalBytes)} available</p></div></div>
      <div class="network-source-facts"><span><small>Peers</small><strong>${item.activePeers || 0} / ${item.peers || 0}</strong></span><span><small>Seeds</small><strong>${item.connectedSeeders || 0}</strong></span><span><small>Uploaded</small><strong>${formatBytes(item.uploadedBytes)}</strong></span></div>
      <span class="state-chip state-${item.activePeers || item.activeStreams ? "cached" : "idle"}">${label}</span>
    </article>`;
  }).join("");
  const list = items.length > 6
    ? `<details class="network-source-drawer"><summary><span>Source details</span><span>${items.length}</span></summary><div class="network-source-list">${sourceRows}</div></details>`
    : `<div class="network-source-list">${sourceRows}</div>`;
  elements.transfers.innerHTML = `<div class="network-stats">
    <span><small>Active peers</small><strong>${peers}</strong></span>
    <span><small>Connected seeds</small><strong>${seeds}</strong></span>
    <span><small>Active streams</small><strong>${streams}</strong></span>
    <span><small>Uploaded</small><strong>${formatBytes(uploaded)}</strong></span>
  </div>${list}`;
}

function renderAudit(items) {
  elements.auditCount.textContent = `${items.length} recent`;
  elements.auditEntries.replaceChildren();
  if (!items.length) {
    elements.auditEntries.append(empty("No administrative changes recorded yet."));
    return;
  }
  elements.auditEntries.innerHTML = items.map((item) => `<article class="source-row">
    <div class="source-copy">
      <h3>${escapeHTML(item.method)} ${escapeHTML(item.path)}</h3>
      <p class="source-meta"><span>${escapeHTML(item.actor)}</span><span>${escapeHTML(item.remoteAddress || "unknown address")}</span><span>${escapeHTML(new Date(item.occurredAt).toLocaleString())}</span></p>
    </div>
    <span class="status ${item.status >= 400 ? "failed" : ""}">${item.status}</span>
  </article>`).join("");
}

function renderSources(items) {
  const focused = elements.sources.querySelector(".source-row:focus")?.dataset.sourceId;
  elements.sourceCount.textContent = `${items.length} total`;
  elements.sources.replaceChildren();
  if (!items.length) {
    elements.sources.append(empty("Upload a .torrent through the API to add a source."));
    return;
  }
  elements.sources.innerHTML = items.map((item) => `<article class="source-row" tabindex="-1">
    <div class="source-copy">
      <h3>${escapeHTML(item.name || item.id)}</h3>
      <p class="source-meta">
        ${item.contentKind === "audiobook" ? "<span>Audiobook</span>" : item.contentKind === "music" ? "<span>Music</span>" : ""}
        <span>${item.tracks || 0} track${item.tracks === 1 ? "" : "s"}</span>
        <span>${item.attached ? "Attached" : "Idle"}</span>
        ${item.paused ? '<span class="tag">Paused</span>' : ""}
        ${item.pinned ? '<span class="tag pinned">Pinned</span>' : ""}
      </p>
    </div>
    <div class="source-actions">
      <button class="button secondary" data-action="${item.paused ? "resume" : "pause"}">${item.paused ? "Resume" : "Pause"}</button>
      <button class="button secondary" data-action="${item.pinned ? "unpin" : "pin"}">${item.pinned ? "Unpin" : "Pin cache"}</button>
      <button class="button danger" data-action="remove">Remove</button>
    </div>
  </article>`).join("");
  Array.from(elements.sources.children).forEach((row, index) => {
    const { id, name } = items[index];
    row.dataset.sourceId = id;
    row.querySelector("[data-action=remove]").dataset.name = name || id;
    if (id === focused) row.focus({ preventScroll: true });
  });
}

function renderLibraryScan(status) {
  const failed = Boolean(status.lastError);
  elements.scanButton.disabled = Boolean(status.scanning);
  elements.scanButton.textContent = status.scanning ? "Scanning…" : "Scan now";
  elements.scanState.className = `pill${status.scanning ? " active" : failed ? " failed" : ""}`;
  elements.scanState.textContent = status.scanning ? "Running" : failed ? "Failed" : "Idle";
  const history = status.history || [];
  elements.scanHistory.replaceChildren();
  if (!history.length) {
    elements.scanHistory.append(empty("No maintenance runs have completed since the server started."));
  } else {
    elements.scanHistory.innerHTML = history.map((run) => {
      const finished = new Date(run.finishedAt).toLocaleString([], { dateStyle: "medium", timeStyle: "short" });
      const warnings = run.warnings || [];
      return `<article class="source-card">
        <div class="source-main"><span class="source-name">${escapeHTML(run.trigger || "scan")} · ${escapeHTML(finished)}</span><span class="source-meta">${run.tracks || 0} tracks · ${warnings.length} warning${warnings.length === 1 ? "" : "s"}${run.error ? ` · ${escapeHTML(run.error)}` : ""}</span>${warnings.length ? `<small>${warnings.slice(0, 3).map(escapeHTML).join(" · ")}</small>` : ""}</div>
      </article>`;
    }).join("");
  }
  if (status.scanning) {
    elements.scanSummary.textContent = "Checking local files and connected sources in the background.";
    return;
  }
  if (failed) {
    elements.scanSummary.textContent = `Last scan failed: ${status.lastError}`;
    return;
  }
  if (status.lastFinishedAt) {
    const finished = new Date(status.lastFinishedAt).toLocaleString([], {
      dateStyle: "medium", timeStyle: "short",
    });
    elements.scanSummary.textContent = `Last completed ${finished} · ${status.tracks || 0} tracks indexed.`;
    return;
  }
  elements.scanSummary.textContent = "No library scan has completed since the server started.";
}

function renderTransferSettings(settings) {
  const download = settings.downloadLimitBytesPerSecond || 0;
  const upload = settings.uploadLimitBytesPerSecond || 0;
  elements.downloadLimit.value = download ? String(Math.round((download / mebibyte) * 1000) / 1000) : "0";
  elements.uploadLimit.value = upload ? String(Math.round((upload / mebibyte) * 1000) / 1000) : "0";
  const describe = (value) => value ? `${formatBytes(value)}/s` : "Unlimited";
  elements.transferSettingsSummary.textContent = `Download ${describe(download)} · Upload ${describe(upload)}`;
}

function renderSoulseekStatus(status) {
  const connected = Boolean(status.configured && status.reachable && status.authenticated);
  const failed = Boolean(status.configured && !connected);
  elements.soulseekState.className = `pill${connected ? " active" : failed ? " failed" : ""}`;
  elements.soulseekState.textContent = connected ? "Connected" : failed ? "Needs attention" : "Not configured";
  elements.soulseekIndicator.className = `provider-indicator${connected ? " online" : failed ? " failed" : ""}`;
  elements.soulseekMessage.textContent = status.message || "slskd status is unavailable.";
  elements.soulseekConfigured.textContent = status.configured ? "Yes" : "No";
  elements.soulseekReachable.textContent = status.reachable ? "Yes" : "No";
  elements.soulseekAuthenticated.textContent = status.authenticated ? "Granted" : "No";
}

function renderCatalog(payload) {
  const artists = payload.artists || [];
  const aliases = payload.aliases || [];
  const options = artists.map((artist) => `<option value="${escapeHTML(artist.id)}">${escapeHTML(artist.name)} · ${artist.albumCount || 0} albums</option>`).join("");
  elements.artistAliasSource.innerHTML = options;
  elements.artistAliasTarget.innerHTML = options;
  if (artists.length > 1) elements.artistAliasTarget.selectedIndex = 1;
  elements.artistAliasCount.textContent = `${aliases.length} alias${aliases.length === 1 ? "" : "es"}`;
  elements.artistAliases.replaceChildren();
  if (!aliases.length) {
    elements.artistAliases.append(empty("No manual artist aliases. Exact case and spacing variants are merged automatically."));
    return;
  }
  elements.artistAliases.innerHTML = aliases.map((alias) => `<article class="source-card">
    <div class="source-main"><span class="source-name">${escapeHTML(alias.aliasName)}</span><span class="source-meta">Shown as ${escapeHTML(alias.targetName)}</span></div>
    <div class="source-actions"><button class="button danger" type="button" data-delete-artist-alias="${escapeHTML(alias.aliasId)}">Remove alias</button></div>
  </article>`).join("");
}

function formatDuration(seconds = 0) {
  const total = Math.max(0, Math.round(Number(seconds) || 0));
  const minutes = Math.floor(total / 60);
  return `${minutes}:${String(total % 60).padStart(2, "0")}`;
}

function renderSoulseekResults(items, collections = [], canAdd = false) {
  const grouped = collections.length ? collections : items.map((item) => ({
    id: item.id,
    name: item.album || "Unknown Album",
    artist: item.artist || "Unknown Artist",
    path: item.path.split("/").slice(0, -1).join("/"),
    peer: item.peer,
    matchedTracks: 1,
    matchedSize: item.size,
    formats: item.suffix ? [item.suffix.toUpperCase()] : [],
    uploadSpeedBytesPerSecond: item.uploadSpeedBytesPerSecond,
    queueLength: item.queueLength,
    freeUploadSlot: item.freeUploadSlot,
    requiresApproval: item.requiresApproval,
    results: [item],
  }));
  const results = [...grouped].sort((left, right) =>
    Number(right.freeUploadSlot) - Number(left.freeUploadSlot) ||
    Number(left.requiresApproval) - Number(right.requiresApproval) ||
    (left.queueLength || 0) - (right.queueLength || 0) ||
    (right.uploadSpeedBytesPerSecond || 0) - (left.uploadSpeedBytesPerSecond || 0)
  );
  elements.soulseekSearchCount.textContent = `${results.length} album${results.length === 1 ? "" : "s"} · ${items.length} match${items.length === 1 ? "" : "es"}`;
  elements.soulseekSearchResults.replaceChildren();
  if (!results.length) {
    elements.soulseekSearchResults.append(empty("No audio results arrived. Try a broader query or search again."));
    return;
  }
  elements.soulseekSearchResults.innerHTML = results.map((group) => {
    const availability = group.requiresApproval ? "Locked" : group.freeUploadSlot ? "Free slot" : "Queued";
    const facts = [
      `${group.matchedTracks} matched track${group.matchedTracks === 1 ? "" : "s"}`,
      formatBytes(group.matchedSize),
      (group.formats || []).join(" / ") || "Audio",
    ];
    const matchRows = (group.results || []).map((item) => `<li>
      <div><span>${escapeHTML(item.title || item.path)}</span><small>${escapeHTML((item.suffix || "audio").toUpperCase())} · ${formatBytes(item.size)} · ${item.durationSeconds ? formatDuration(item.durationSeconds) : "Unknown length"}${item.bitRate ? ` · ${item.bitRate} kbps` : ""}</small></div>
      <button class="button secondary" type="button" data-add-soulseek="track" data-source-id="${escapeHTML(item.id)}" ${item.requiresApproval || !canAdd ? "disabled" : ""}>${item.requiresApproval ? "Locked" : canAdd ? "Add track" : "No add access"}</button>
    </li>`).join("");
    const trackList = group.matchedTracks > 1
      ? `<details class="search-matches"><summary>Show ${group.matchedTracks} matched tracks</summary><ol class="search-match-list">${matchRows}</ol></details>`
      : `<ol class="search-match-list">${matchRows}</ol>`;
    return `<article class="source-row search-result">
      <div class="source-copy">
        <div class="search-result-title"><h3>${escapeHTML(group.artist || "Unknown Artist")} — ${escapeHTML(group.name || "Unknown Album")}</h3><span class="status ${group.requiresApproval ? "failed" : ""}">${availability}</span></div>
        <p class="search-path">${escapeHTML(group.path)}</p>
        <p class="source-meta">${facts.map((fact) => `<span>${escapeHTML(fact)}</span>`).join("")}</p>
      </div>
      <dl class="search-peer-facts">
        <div><dt>Peer</dt><dd>${escapeHTML(group.peer || "Unknown")}</dd></div>
        <div><dt>Upload</dt><dd>${formatBytes(group.uploadSpeedBytesPerSecond)}/s</dd></div>
        <div><dt>Queue</dt><dd>${Number(group.queueLength) || 0}</dd></div>
      </dl>
      <div class="search-actions">
        <button class="button primary search-add" type="button" data-preview-soulseek-album data-source-id="${escapeHTML(group.id)}" ${group.requiresApproval ? "disabled" : ""}>${canAdd ? "Review & add whole album" : "View full album"}</button>
      </div>
      ${trackList}
    </article>`;
  }).join("");
}

function renderSoulseekAlbumPreview(article, album, sourceId) {
  const tracks = album.tracks || [];
  const totalSize = tracks.reduce((sum, track) => sum + (Number(track.size) || 0), 0);
  const totalDuration = tracks.reduce((sum, track) => sum + (Number(track.durationSeconds) || 0), 0);
  let preview = article.querySelector(".album-preview");
  if (!preview) {
    preview = document.createElement("section");
    preview.className = "album-preview";
    article.append(preview);
  }
  preview.innerHTML = `
    <div class="album-preview-heading">
      <div>
        <span class="card-kicker">Remote album</span>
        <h4>${escapeHTML(album.artist || "Unknown Artist")} — ${escapeHTML(album.name || "Unknown Album")}</h4>
        <p>${tracks.length} track${tracks.length === 1 ? "" : "s"} · ${formatBytes(totalSize)} · ${formatDuration(totalDuration)} · ${album.hasArtwork ? "Cover found" : "No cover found"}</p>
      </div>
      <button class="button primary" type="button" data-import-soulseek-album data-source-id="${escapeHTML(sourceId)}" ${state.session?.permissions?.includes(permissions.soulseekAdd) ? "" : "disabled"}>${state.session?.permissions?.includes(permissions.soulseekAdd) ? "Import album" : "No import access"}</button>
    </div>
    <ol class="album-track-list">
      ${tracks.map((track) => `<li>
        <span>${escapeHTML(track.title)}</span>
        <small>${escapeHTML((track.suffix || "audio").toUpperCase())} · ${formatBytes(track.size)} · ${track.durationSeconds ? formatDuration(track.durationSeconds) : "Unknown length"}</small>
      </li>`).join("")}
    </ol>`;
}

const discovery = {
  form: document.querySelector("#discovery-form"),
  scopeLoaded: false,
  scopeChanged: false,
  controls: document.querySelector("#discovery-controls"),
  sort: document.querySelector("#discovery-sort"),
  order: document.querySelector("#discovery-order"),
  filters: document.querySelector("#discovery-filters"),
  filterCount: document.querySelector("#discovery-filter-count"),
  query: document.querySelector("#discovery-query"),
  scope: document.querySelector("#discovery-scope"),
  cancel: document.querySelector("#discovery-cancel"),
  count: document.querySelector("#discovery-count"),
  message: document.querySelector("#discovery-message"),
  sources: document.querySelector("#discovery-sources"),
  results: document.querySelector("#discovery-results"),
  pages: document.querySelector("#discovery-pages"),
  prev: document.querySelector("#discovery-prev"),
  next: document.querySelector("#discovery-next"),
  more: document.querySelector("#discovery-more"),
  range: document.querySelector("#discovery-range"),
};
const discoveryEndpoint = "/api/v1/discovery/searches";
const discoveryPageSize = 50;
let activeDiscovery = null;

const showDiscoverySettings = createDiscoverySettings({
  api,
  defaultsEditor: editDiscoveryDefaults,
  onSaved(filters) {
    // Previews are bound to the settings version used to start a search.
    if (activeDiscovery) {
      clearDiscovery();
      discovery.message.textContent = "Settings changed. Search again to use the new settings.";
    }
    discovery.scope.value = filters.scope || "music";
    discovery.scopeLoaded = true;
    discovery.scopeChanged = false;
    discovery.scopeRequest = null;
  },
});

document.querySelector("#manage-indexers").onclick = () => {
  activatePage("settings");
  document.querySelector("#indexer-title").focus({ preventScroll: true });
  document.querySelector("#indexer-settings").scrollIntoView({ block: "start" });
};

async function loadDiscoveryScope() {
  if (discovery.scopeLoaded) return;
  discovery.scopeLoaded = true;
  const request = discovery.scopeRequest = api("/api/v1/settings/discovery");
  try {
    const { filters } = await request;
    if (request === discovery.scopeRequest && discovery.scopeLoaded && !activeDiscovery && !discovery.scopeChanged && filters?.scope) {
      discovery.scope.value = filters.scope;
    }
  } catch {
    // The scope selector remains usable if defaults are unavailable.
  }
}

function clearDiscovery() {
  closePreview();
  const previous = activeDiscovery;
  activeDiscovery = null;
  if (previous) {
    window.clearTimeout(previous.timer);
    if (previous.running && previous.path) {
      api(previous.path, { method: "DELETE" }).catch(() => {});
    }
  }
  discovery.message.className = "form-message";
  discovery.message.textContent = "";
  discovery.count.textContent = "No search";
  discovery.sources.replaceChildren();
  discovery.results.replaceChildren();
  discovery.controls.hidden = discovery.cancel.hidden = discovery.pages.hidden = true;
  discovery.filters.reset();
  discovery.filters.elements.indexer.length = 1;
  discovery.sort.value = "relevance";
  discovery.order.value = "desc";
}

function setDiscoveryDefaults(defaults, fields = discovery.filters.elements) {
  fields.formats.value = (defaults.formats || []).join(", ");
  fields.collectionKind.value = defaults.collectionKind || "";
  fields.freeleechOnly.checked = Boolean(defaults.freeleechOnly);
  for (const key of ["minSeeders", "fromYear", "toYear"]) fields[key].value = defaults[key] || "";
  for (const key of ["minSizeBytes", "maxSizeBytes"]) fields[key].value = defaults[key] ? defaults[key] / mebibyte : "";
}

function discoveryFilters(form = discovery.filters) {
  const params = new URLSearchParams();
  for (const [key, raw] of new FormData(form)) {
    const value = raw.trim();
    if (!value) continue;
    if (key === "indexer") {
      const [connection, indexer] = JSON.parse(value);
      params.set("connectionId", connection);
      params.set("indexerId", indexer);
    } else if (key === "formats") {
      value.split(",").map((item) => item.trim()).filter(Boolean).forEach((format) => params.append("format", format));
    } else if (key === "minSizeBytes" || key === "maxSizeBytes") {
      params.set(key, Math.round(Number(value) * mebibyte));
    } else {
      params.set(key, value);
    }
  }
  return params;
}

function editDiscoveryDefaults(container, defaults) {
  const grid = document.createElement("div");
  grid.className = "discovery-fields";
  const scope = discovery.scope.closest("label").cloneNode(true);
  scope.querySelector("select").removeAttribute("id");
  scope.querySelector("select").name = "scope";
  grid.append(scope);
  const names = ["collectionKind", "formats", "minSizeBytes", "maxSizeBytes", "fromYear", "toYear", "minSeeders", "freeleechOnly"];
  for (const name of names) grid.append(discovery.filters.elements[name].closest("label").cloneNode(true));
  container.append(grid);
  const form = container.form;
  form.elements.scope.value = defaults.scope || "music";
  setDiscoveryDefaults(defaults, form.elements);
  return () => {
    if (!validDiscoveryBounds(form.elements)) return;
    const params = discoveryFilters(form);
    const filters = { scope: params.get("scope"), formats: params.getAll("format"), freeleechOnly: params.has("freeleechOnly") };
    if (params.has("collectionKind")) filters.collectionKind = params.get("collectionKind");
    for (const key of ["minSizeBytes", "maxSizeBytes", "fromYear", "toYear", "minSeeders"]) {
      if (params.has(key)) filters[key] = Number(params.get(key));
    }
    return filters;
  };
}

function validDiscoveryBounds(fields) {
  for (const [lower, upper] of [["fromYear", "toYear"], ["minSizeBytes", "maxSizeBytes"]]) {
    const max = fields[upper];
    if (max.valueAsNumber > 0 && max.valueAsNumber < fields[lower].valueAsNumber) {
      max.setCustomValidity("The upper bound must be at least the lower bound.");
      max.reportValidity();
      max.setCustomValidity("");
      return false;
    }
  }
  return true;
}

function applyDiscoveryFilters() {
  if (!validDiscoveryBounds(discovery.filters.elements)) return;
  activeDiscovery.filters = discoveryFilters();
  readDiscovery(activeDiscovery, 0);
}

function renderDiscovery(search, view) {
  search.batch = view.batch;
  search.running = view.state === "running";
  search.expiresAt = Date.parse(view.expiresAt);
  discovery.controls.hidden = !view.sources.length;
  const applied = new Set(search.filters.keys());
  applied.delete("connectionId");
  discovery.filterCount.textContent = applied.size ? `(${applied.size} active)` : "";
  discovery.cancel.hidden = !search.running;
  discovery.cancel.disabled = false;
  discovery.count.textContent = `${view.total} result${view.total === 1 ? "" : "s"}`;
  const emptyMessage = view.sources.some((source) => source.count) ? "No results match the filters." : "No results found.";
  const incomplete = view.sources.filter(source => ["failed", "skipped"].includes(source.state)).length;
  let completed = view.total ? "Search complete." : emptyMessage;
  if (incomplete && incomplete === view.sources.length && !view.total) {
    completed = "No indexer could complete this search. Check the statuses below.";
  } else if (incomplete) {
    const warning = "Some indexers failed or skipped this search.";
    completed = view.total ? "Partial results. " + warning : warning + " " + emptyMessage;
  }
  const messages = {
    running: view.batch > 1 ? "Loading more results…" : "Searching…",
    cancelled: "Search cancelled.",
    completed,
    failed: view.batch > 1 ? "Could not load more results." : "All indexers failed.",
  };
  discovery.message.classList.toggle("error", view.state === "failed");
  discovery.message.textContent = view.sources.length ? messages[view.state] : "No active indexers. Open Manage indexers to add or enable a connection.";
  const connections = new Map(view.sources.map((source) => [source.connectionId, source.connectionName]));
  discovery.sources.replaceChildren(...view.sources.map((source) => {
    const item = document.createElement("li");
    item.className = source.state === "failed" ? "pill failed" : "pill";
    const name = [source.connectionName, source.indexerId].filter(Boolean).join(" / ");
    if (source.indexerId) {
      const key = JSON.stringify([source.connectionId, source.indexerId]);
      if (!search.indexers.has(key)) {
        discovery.filters.elements.indexer.add(new Option(name, key));
        search.indexers.add(key);
      }
    }
    const detail = source.failure ? source.failure.replaceAll("_", " ") : source.state;
    item.textContent = `${name} · ${detail}${source.state === "completed" ? " · " + source.count : ""}`;
    return item;
  }));
  const kinds = { music: "Music", audiobook: "Audiobook", unknown: "Unknown" };
  const focused = discovery.results.querySelector("summary:focus")?.parentElement.dataset.id;
  discovery.results.innerHTML = view.results.map((result) => {
    const offers = result.offers.map((offer) => {
      const size = offer.sizeBytes == null ? "" : formatBytes(offer.sizeBytes, true);
      const label = offer.indexerName || [connections.get(offer.connectionId), offer.indexerId].filter(Boolean).join(" / ");
      const seeders = offer.seeders == null ? "" : `${offer.seeders} seeder${offer.seeders === 1 ? "" : "s"}`;
      const date = offer.publishedAt ? new Date(offer.publishedAt).toLocaleDateString() : "";
      const facts = [offer.format?.toUpperCase(), size, seeders, offer.freeleech && "Freeleech", date].filter(Boolean);
      return { id: offer.offerId, label, title: offer.title, facts: facts.join(" · ") };
    });
    const collection = result.collectionKind === "unknown" ? "" : result.collectionKind.replaceAll("_", " ");
    const summary = offers.length === 1 ? [offers[0].label, offers[0].facts] : [`${offers.length} offers`];
    const details = [collection, result.artist || result.author, result.series, result.year, ...summary].filter(Boolean);
    const id = encodeURIComponent(result.id);
    return `<details class="source-row discovery-result" name="discovery-selection" data-id="${id}" ${search.selected === result.id ? "open" : ""}>
      <summary><span class="status">${kinds[result.contentKind] || "Unknown"}</span> <strong>${escapeHTML(result.title)}</strong>
        <span class="source-meta">${details.map((detail) => `<span>${escapeHTML(detail)}</span>`).join("")}</span>
      </summary>
      <ul class="discovery-offers">${offers.map((offer) => `<li><strong>${escapeHTML(offer.label)}</strong> · <span class="offer-title">${escapeHTML(offer.title)}</span>
        <span class="source-meta">${escapeHTML(offer.facts)}</span>
        <button type="button" class="button secondary" data-preview="${encodeURIComponent(offer.id)}">Preview</button></li>`).join("")}</ul>
    </details>`;
  }).join("");
  if (focused) {
    const card = Array.from(discovery.results.children).find((item) => item.dataset.id === focused);
    card?.querySelector("summary").focus({ preventScroll: true });
  }
  const multiplePages = view.total > discoveryPageSize;
  discovery.more.hidden = search.running || !view.sources.some((source) => source.hasMore);
  discovery.more.disabled = false;
  discovery.pages.hidden = !multiplePages && discovery.more.hidden;
  discovery.prev.hidden = discovery.next.hidden = discovery.range.hidden = !multiplePages;
  discovery.range.textContent = `${view.offset + 1}–${view.offset + view.results.length} of ${view.total}`;
  discovery.prev.disabled = view.offset === 0;
  discovery.next.disabled = view.offset + discoveryPageSize >= view.total;
  if (search.running) search.timer = window.setTimeout(() => readDiscovery(search), 1000);
}

function discoveryError(search, error) {
  if (search !== activeDiscovery) return;
  if (search.running && Date.now() < search.expiresAt && (!error.status || error.status >= 500)) {
    search.timer = window.setTimeout(() => readDiscovery(search), 1000);
  }
  if ([401, 403, 404].includes(error.status)) {
    search.running = false;
    clearDiscovery();
  }
  discovery.cancel.disabled = discovery.more.disabled = false;
  discovery.message.className = "form-message error";
  discovery.message.textContent = error.status === 404 ? "Search expired. Start a new search." : error.message;
}

async function readDiscovery(search, offset = search.offset, cancel = false) {
  if (search.loadingMore) {
    search.offset = offset;
    return;
  }
  window.clearTimeout(search.timer);
  // A page change or cancellation can overtake a poll already in flight.
  const request = ++search.request;
  try {
    if (cancel) await api(search.path, { method: "DELETE" });
    if (search !== activeDiscovery || request !== search.request) return;
    const params = new URLSearchParams(search.filters);
    if (!params.size) params.set("defaults", "false");
    params.set("sort", discovery.sort.value);
    params.set("order", discovery.order.value);
    const anchor = search.selected;
    if (anchor) params.set("anchorId", anchor);
    params.set("offset", offset);
    params.set("limit", discoveryPageSize);
    const view = await api(`${search.path}?${params}`);
    if (search !== activeDiscovery || request !== search.request) return;
    if (search.selected !== anchor) return readDiscovery(search, offset);
    if (view.total && !view.results.length && offset >= view.total) {
      return readDiscovery(search, Math.floor((view.total - 1) / discoveryPageSize) * discoveryPageSize);
    }
    search.offset = view.offset;
    renderDiscovery(search, view);
  } catch (error) {
    if (request === search.request) discoveryError(search, error);
  }
}

async function loadMoreDiscovery(search) {
  if (search.running || search.loadingMore) return;
  const authorization = state.authorization;
  search.loadingMore = true;
  discovery.more.disabled = true;
  discovery.message.textContent = "Loading more results…";
  // Discard any outstanding page read. Keep the current cards until the
  // next GET returns the complete, filtered snapshot.
  search.request++;
  try {
    await api(`${search.path}/more`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ batch: search.batch }),
    });
    search.running = true;
    if (search !== activeDiscovery) {
      if (state.authorization === authorization) await api(search.path, { method: "DELETE" });
      return;
    }
  } catch (error) {
    // Another client may already have advanced this session.
    if (error.status !== 409) {
      discoveryError(search, error);
      return;
    }
  } finally {
    search.loadingMore = false;
  }
  if (search === activeDiscovery) readDiscovery(search);
}

async function startDiscovery() {
  const text = discovery.query.value.trim();
  if (!text) {
    if (activeDiscovery) discovery.scope.value = activeDiscovery.scope;
    discovery.message.textContent = "Enter search terms.";
    return;
  }
  if (activeDiscovery?.selected && !window.confirm("Start a new search and close the selected result?")) {
    discovery.scope.value = activeDiscovery.scope;
    return;
  }
  clearDiscovery();
  const search = { scope: discovery.scope.value, offset: 0, request: 0, running: true, indexers: new Set() };
  activeDiscovery = search;
  discovery.message.textContent = "Starting search…";
  const authorization = state.authorization;
  try {
    const view = await api(discoveryEndpoint, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ text, scope: search.scope }),
    });
    search.path = `${discoveryEndpoint}/${encodeURIComponent(view.searchId)}`;
    if (search !== activeDiscovery) {
      if (view.state === "running" && state.authorization === authorization) {
        await api(search.path, { method: "DELETE" });
      }
      return;
    }
    setDiscoveryDefaults(view.defaults || {});
    search.filters = discoveryFilters();
    renderDiscovery(search, view);
  } catch (error) {
    discoveryError(search, error);
  }
}

discovery.form.addEventListener("submit", (event) => {
  event.preventDefault();
  startDiscovery();
});
discovery.filters.addEventListener("submit", (event) => {
  event.preventDefault();
  applyDiscoveryFilters();
});
document.querySelector("#discovery-clear").addEventListener("click", () => {
  discovery.filters.reset();
  applyDiscoveryFilters();
});
discovery.sort.addEventListener("change", () => {
  discovery.order.value = discovery.sort.value === "title" ? "asc" : "desc";
  readDiscovery(activeDiscovery, 0);
});
discovery.order.addEventListener("change", () => readDiscovery(activeDiscovery, 0));
discovery.scope.addEventListener("change", () => {
  discovery.scopeChanged = true;
  if (activeDiscovery) startDiscovery();
});
discovery.cancel.addEventListener("click", () => {
  discovery.cancel.disabled = true;
  discovery.prev.disabled = discovery.next.disabled = true;
  readDiscovery(activeDiscovery, activeDiscovery.offset, true);
});
const preview = {
  dialog: document.querySelector("#discovery-preview"),
  title: document.querySelector("#preview-title"),
  source: document.querySelector("#preview-source"),
  status: document.querySelector("#preview-status"),
  contents: document.querySelector("#preview-contents"),
  close: document.querySelector("#preview-close"),
  peers: document.querySelector("#preview-peers"),
  type: document.querySelector("#preview-type"),
  kind: document.querySelector("#preview-kind"),
  feedback: document.querySelector("#preview-feedback"),
  confirm: document.querySelector("#preview-confirm"),
  importButton: document.querySelector("#preview-import"),
  again: document.querySelector("#preview-again"),
  actions: document.querySelector("#preview-actions"),
};
let previewSelection = null;

function closePreview() {
  previewSelection?.controller.abort();
  previewSelection = null;
  preview.dialog.close();
  resetPreviewContents();
}

function setPreviewAction(button) {
  preview.jobAction?.remove();
  preview.jobAction = button;
  if (button) preview.actions.append(button);
}

function resetPreviewContents() {
  setPreviewAction(null);
  preview.contents.hidden = true;
  preview.contents.replaceChildren();
  preview.type.hidden = preview.feedback.hidden = preview.confirm.hidden = preview.again.hidden = true;
  preview.importButton.hidden = true;
  preview.importButton.disabled = false;
  preview.kind.value = "";
  preview.kind.disabled = false;
  preview.feedback.className = "form-message";
}

function previewDisc(disc, showMatches) {
  const name = disc.number ? `Disc ${disc.number}` : "Tracks without a disc number";
  return `<h5>${escapeHTML(name)} <span>${formatBytes(disc.sizeBytes, true)}</span></h5>
    <ol class="preview-list">${disc.tracks.map((track) => `<li>
      <span class="preview-number">${escapeHTML(track.number || "–")}</span>
      <span>${escapeHTML(track.title)}${showMatches && track.possibleMatch ? ' <small class="preview-match">Possible match</small>' : ""}</span>
      <span class="preview-size">${escapeHTML(track.format.toUpperCase())} · ${formatBytes(track.sizeBytes, true)}</span>
    </li>`).join("")}</ol>`;
}

// Build long track lists only when the corresponding album is opened.
function previewGroup(label, contents, open = false) {
  const group = document.createElement("details");
  group.innerHTML = `<summary>${label}</summary>`;
  if (open) {
    group.open = true;
    group.insertAdjacentHTML("beforeend", contents());
  } else {
    group.addEventListener("toggle", () => group.insertAdjacentHTML("beforeend", contents()), { once: true });
  }
  return group;
}

function renderPreviewContents(data, contentKind) {
  const { tracks, files, totalBytes, albums, skippedFiles = [], possibleMatches, matchesUnavailable } = data;
  const matches = matchesUnavailable ? "Library comparison unavailable" :
    `${possibleMatches} possible library match${possibleMatches === 1 ? "" : "es"}`;
  const type = { music: "Music · ", audiobook: "Audiobook · " }[contentKind] || "";
  preview.status.textContent = `${type}${albums.length} album${albums.length === 1 ? "" : "s"} · ${tracks} audio track${tracks === 1 ? "" : "s"} · ${files} file${files === 1 ? "" : "s"} · ${formatBytes(totalBytes, true)} · ${matches}`;
  const groups = albums.map((album, index) => {
    const count = matchesUnavailable ? 0 : album.discs.reduce((sum, disc) =>
      sum + disc.tracks.filter((track) => track.possibleMatch).length, 0);
    const label = `<strong>${escapeHTML(album.title)}</strong> · ${escapeHTML(album.artist)}
      <span class="preview-size">${formatBytes(album.sizeBytes, true)}</span>
      ${count ? `<small class="preview-match">${count} possible match${count === 1 ? "" : "es"}</small>` : ""}`;
    return previewGroup(label, () => album.discs.map((disc) => previewDisc(disc, !matchesUnavailable)).join(""), index === 0);
  });
  if (skippedFiles.length) {
    groups.push(previewGroup(`Skipped files (${skippedFiles.length})`, () =>
      `<ul class="preview-list">${skippedFiles.map((file) => `<li>
        <span>${escapeHTML(file.path)}</span>
        <span class="preview-size">${file.reason === "artwork" ? "Artwork" : "Unsupported"} · ${formatBytes(file.sizeBytes, true)}</span>
      </li>`).join("")}</ul>`));
  }
  preview.contents.replaceChildren(...groups);
  preview.contents.hidden = false;
  preview.contents.scrollTop = 0;
}

async function requestPreview(selection, fetchPeers) {
  const { resultId, offerId, controller, path } = selection;
  resetPreviewContents();
  selection.previewId = "";
  selection.job = null;
  preview.close.textContent = "Cancel";
  preview.peers.hidden = true;
  preview.status.className = "form-message";
  preview.status.textContent = fetchPeers ? "Waiting for peer metadata (up to 45 seconds)…" : "Reading metadata…";
  try {
    const receipt = await api(`${path}/preview`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      signal: controller.signal,
      body: JSON.stringify({ resultId, offerId, fetchPeers }),
    });
    if (selection !== previewSelection) return;
    if (receipt.needsPeers) {
      preview.status.classList.add("warning");
      preview.status.textContent = "This magnet may require a peer connection. Peers can see your server’s IP address. Only metadata will be requested.";
      preview.peers.hidden = false;
    } else {
      renderPreviewContents(receipt.preview, receipt.contentKind);
      selection.previewId = receipt.previewId;
      selection.contentKind = receipt.contentKind;
      preview.type.hidden = receipt.contentKind !== "unknown";
      preview.confirm.hidden = !receipt.previewId;
      preview.confirm.disabled = !preview.type.hidden;
    }
  } catch (error) {
    if (selection !== previewSelection) return;
    preview.status.classList.add("error");
    preview.status.textContent = error.status === 404 ? "Search expired or offer unavailable. Start a new search." : error.message;
    if (!error.status || error.status >= 500 || error.status === 429) {
      if (fetchPeers) preview.peers.hidden = false;
      else preview.again.hidden = false;
    } else if (error.status === 409) {
      preview.again.hidden = false;
    }
  } finally {
    if (selection === previewSelection) preview.close.textContent = "Close";
  }
}

async function confirmPreview(selection) {
  const { resultId, offerId, previewId, controller, path } = selection;
  const contentKind = preview.type.hidden ? selection.contentKind : preview.kind.value;
  if (!previewId || !contentKind || preview.confirm.disabled) return;
  preview.confirm.disabled = preview.kind.disabled = true;
  preview.close.textContent = "Cancel";
  preview.feedback.hidden = false;
  preview.feedback.className = "form-message";
  preview.feedback.textContent = "Checking the reviewed metadata…";
  try {
    const receipt = await api(`${path}/confirm`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      signal: controller.signal,
      body: JSON.stringify({ resultId, offerId, previewId, contentKind }),
    });
    if (selection !== previewSelection) return;
    if (!receipt.confirmed || receipt.previewId !== previewId) throw new Error("Could not confirm this selection.");
    preview.confirm.hidden = preview.type.hidden = true;
    const type = receipt.contentKind === "audiobook" ? "Audiobook" : "Music";
    preview.feedback.textContent = `${type} selection confirmed. Import adds all audio tracks to the library.`;
    preview.importButton.hidden = false;
  } catch (error) {
    if (selection !== previewSelection) return;
    preview.feedback.classList.add("error");
    preview.feedback.textContent = error.status === 404 ? "Search expired or offer unavailable. Start a new search." : error.message;
    if ([401, 403, 404, 409].includes(error.status)) {
      preview.confirm.hidden = preview.type.hidden = true;
      preview.again.hidden = error.status !== 409;
      selection.previewId = "";
    } else {
      preview.confirm.disabled = preview.kind.disabled = false;
    }
  } finally {
    if (selection === previewSelection) preview.close.textContent = "Close";
  }
}

function renderPreviewImport(selection, job) {
  selection.job = job;
  selection.statusInterrupted = false;
  preview.importButton.hidden = preview.again.hidden = true;
  preview.feedback.className = "form-message";
  setPreviewAction(importAction(job, selection));
  switch (job.state) {
    case "ready": {
      const notice = job.warnings ? ` ${scanWarnings(job.warnings)}.` : "";
      preview.feedback.textContent = `Source imported · ${job.tracks} audio track${job.tracks === 1 ? "" : "s"} in the catalog.${notice} Playback depends on available peers or cached audio.`;
      break;
    }
    case "failed":
      preview.feedback.classList.add("error");
      preview.feedback.textContent = "Import failed. " + (job.error || "Review the offer again.");
      preview.again.hidden = Boolean(job.retryFrom);
      break;
    case "scanning":
      preview.feedback.textContent = "Metadata saved. Waiting for the library scan. You can close this window and follow Recent imports.";
      break;
    default:
      preview.feedback.textContent = "Fetching metadata. You can close this window and follow Recent imports.";
  }
}

function updatePreviewJob(items) {
  const previous = previewSelection?.job;
  if (!previous?.id) return;
  const job = items.find(item => item.id === previous.id && (!previous.sourceId || item.sourceId === previous.sourceId));
  if (!job) {
    previewSelection.job = null;
    setPreviewAction(null);
    preview.feedback.className = "form-message error";
    preview.feedback.textContent = "This import is no longer listed. Review the offer again.";
    preview.again.hidden = false;
  } else if (job.state !== previous.state || job.updatedAt !== previous.updatedAt || previewSelection.statusInterrupted) {
    renderPreviewImport(previewSelection, job);
  }
}

function interruptPreviewStatus() {
  const job = previewSelection?.job;
  if (!job || !["scanning", "fetching_metadata"].includes(job.state)) return;
  previewSelection.statusInterrupted = true;
  preview.feedback.className = "form-message error";
  preview.feedback.textContent = "Could not check import progress. The job may still be running.";
  const button = document.createElement("button");
  button.type = "button";
  button.className = "button primary";
  button.textContent = "Check status";
  button.onclick = () => {
    button.disabled = true;
    refresh();
  };
  setPreviewAction(button);
}

async function importPreview(selection) {
  if (!selection || preview.importButton.hidden || preview.importButton.disabled) return;
  const { resultId, offerId, previewId, path } = selection;
  const authorization = state.authorization;
  preview.importButton.disabled = true;
  preview.feedback.className = "form-message";
  preview.feedback.textContent = "Saving metadata and scanning the library…";
  try {
    // Closing a preview should not interrupt a submitted library scan.
    const receipt = await api(`${path}/import`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ resultId, offerId, previewId }),
    });
    if (selection === previewSelection) {
      renderPreviewImport(selection, { ...receipt.import, id: receipt.import.jobId });
    }
    if (authorization === state.authorization) refresh();
  } catch (error) {
    const retryable = !error.status || error.status >= 500;
    if (retryable && authorization === state.authorization) refresh();
    if (selection !== previewSelection) return;
    preview.importButton.hidden = !retryable;
    preview.importButton.disabled = !retryable;
    preview.feedback.classList.add("error");
    preview.feedback.textContent = error.status === 404 ? "Search expired. Start a new search." :
      retryable ? "Could not confirm the import. Check Recent imports. You can safely retry this selection." : error.message;
    preview.again.hidden = error.status !== 409;
  }
}

discovery.results.addEventListener("click", (event) => {
  const button = event.target.closest("[data-preview]");
  if (!button || !activeDiscovery) return;
  const offer = button.closest("li");
  preview.title.textContent = offer.querySelector(".offer-title").textContent;
  preview.source.textContent = offer.querySelector("strong").textContent;
  previewSelection = {
    path: activeDiscovery.path,
    resultId: decodeURIComponent(button.closest(".discovery-result").dataset.id),
    offerId: decodeURIComponent(button.dataset.preview),
    controller: new AbortController(),
  };
  preview.dialog.showModal();
  requestPreview(previewSelection, false);
});
preview.kind.addEventListener("change", () => { preview.confirm.disabled = !preview.kind.value; });
preview.confirm.addEventListener("click", () => confirmPreview(previewSelection));
preview.importButton.addEventListener("click", () => importPreview(previewSelection));
preview.again.addEventListener("click", () => requestPreview(previewSelection, false));
preview.peers.addEventListener("click", () => requestPreview(previewSelection, true));
preview.close.addEventListener("click", closePreview);
preview.dialog.addEventListener("cancel", closePreview);

discovery.results.addEventListener("toggle", (event) => {
  if (!activeDiscovery || !event.target.matches(".discovery-result")) return;
  const id = decodeURIComponent(event.target.dataset.id);
  if (event.target.open) activeDiscovery.selected = id;
  else if (activeDiscovery.selected === id) activeDiscovery.selected = "";
}, true);
discovery.more.addEventListener("click", (event) => {
  if (event.detail <= 1) loadMoreDiscovery(activeDiscovery);
});
function changeDiscoveryPage(direction) {
  activeDiscovery.selected = "";
  readDiscovery(activeDiscovery, activeDiscovery.offset + direction * discoveryPageSize);
}
discovery.prev.addEventListener("click", () => changeDiscoveryPage(-1));
discovery.next.addEventListener("click", () => changeDiscoveryPage(1));

let refreshRequest = 0;

async function refresh() {
  if (!state.authorization) return;
  const request = ++refreshRequest;
  const authorization = state.authorization;
  const current = () => request === refreshRequest && authorization === state.authorization;
  elements.refresh.disabled = true;
  try {
    const session = await api("/api/v1/session");
    if (!current()) return;
    state.session = session;
    const allowed = new Set(session.permissions || []);
    const canMonitor = allowed.has(permissions.monitoring);
    const canManageSources = allowed.has(permissions.sources);
    if (!canManageSources) {
      showDiscoverySettings(false);
      clearDiscovery();
      discovery.form.reset();
      discovery.scopeLoaded = discovery.scopeChanged = false;
    }
    const canSearchSoulseek = allowed.has(permissions.soulseekSearch);
    const canManageUsers = allowed.has(permissions.users);
    const canManageCatalog = allowed.has(permissions.catalog);
    const [cache, importPayload, downloadPayload, transferPayload, sourcePayload, userPayload, scanStatus, transferSettings, soulseekStatus, catalogPayload, auditPayload] = await Promise.all([
      canMonitor ? api("/api/v1/cache/status") : Promise.resolve({}),
      canManageSources ? api("/api/v1/imports") : Promise.resolve({ imports: [] }),
      canMonitor ? api("/api/v1/downloads") : Promise.resolve({ downloads: [] }),
      canMonitor ? api("/api/v1/transfers") : Promise.resolve({ transfers: [] }),
      canManageSources ? api("/api/v1/torrents") : Promise.resolve({ sources: [] }),
      canManageUsers ? api("/api/v1/users") : Promise.resolve({ users: [] }),
      canManageSources ? api("/api/v1/library/scan") : Promise.resolve({}),
      canManageSources ? api("/api/v1/settings/transfers") : Promise.resolve({}),
      canSearchSoulseek ? api("/api/v1/providers/soulseek/status") : Promise.resolve({}),
      canManageCatalog ? api("/api/v1/catalog/artists") : Promise.resolve({ artists: [], aliases: [] }),
      canMonitor ? api("/api/v1/audit?limit=50") : Promise.resolve({ entries: [] }),
    ]);
    if (!current()) return;
    const imports = importPayload.imports || [];
    const downloads = downloadPayload.downloads || [];
    const transfers = transferPayload.transfers || [];
    const sources = sourcePayload.sources || [];
    const users = userPayload.users || [];
    elements.addSourceSection.hidden = !canManageSources;
    elements.sourcesSection.hidden = !canManageSources;
    elements.downloadsSection.hidden = !canMonitor;
    elements.transfersSection.hidden = !canMonitor;
    elements.prefetchSection.hidden = !canManageSources;
    elements.usersSection.hidden = !canManageUsers;
    configureNavigation(session);
    renderSummary(cache, imports, downloads, transfers, sources, users, session);
    renderImports(imports);
    renderDownloads(downloads, transfers, canManageSources);
    renderTransfers(transfers);
    if (canMonitor) renderAudit(auditPayload.entries || []);
    renderSources(sources);
    updatePreviewJob(imports);
    renderUsers(users, session);
    if (canManageCatalog) renderCatalog(catalogPayload);
    if (canManageSources) renderLibraryScan(scanStatus);
    if (canManageSources) renderTransferSettings(transferSettings);
    if (canSearchSoulseek) renderSoulseekStatus(soulseekStatus);
    elements.updatedAt.textContent = `Updated ${new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}`;
    elements.loginError.textContent = "";
    showDashboard(true);
    const active = imports.some((item) => item.state === "fetching_metadata" || item.state === "scanning") ||
      downloads.some(isActiveDownload) || scanStatus.scanning;
    window.clearTimeout(state.refreshTimer);
    if (active) state.refreshTimer = window.setTimeout(refresh, 3000);
  } catch (error) {
    if (!current()) return;
    if (error.status === 401) {
      state.authorization = "";
      sessionStorage.removeItem("peerphonic.authorization");
      showDashboard(false);
      elements.loginError.textContent = "The username or password is incorrect.";
    } else {
      interruptPreviewStatus();
      elements.connection.textContent = "Connection error";
      elements.connection.classList.remove("online");
      elements.loginError.textContent = error.message;
    }
  } finally {
    if (request === refreshRequest) elements.refresh.disabled = false;
  }
}

elements.loginForm.addEventListener("submit", (event) => {
  event.preventDefault();
  const credentials = new TextEncoder().encode(`${elements.username.value}:${elements.password.value}`);
  let binary = "";
  credentials.forEach((byte) => { binary += String.fromCharCode(byte); });
  state.authorization = `Basic ${btoa(binary)}`;
  sessionStorage.setItem("peerphonic.authorization", state.authorization);
  refresh();
});

elements.refresh.addEventListener("click", refresh);
elements.scanButton.addEventListener("click", async () => {
  elements.scanButton.disabled = true;
  elements.scanButton.textContent = "Starting…";
  try {
    const status = await api("/api/v1/library/scan", { method: "POST" });
    renderLibraryScan(status);
    window.clearTimeout(state.refreshTimer);
    state.refreshTimer = window.setTimeout(refresh, 1000);
  } catch (error) {
    elements.scanButton.disabled = false;
    elements.scanButton.textContent = "Scan now";
    elements.scanState.className = "pill failed";
    elements.scanState.textContent = "Failed";
    elements.scanSummary.textContent = error.message;
  }
});
elements.transferSettingsForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const button = elements.transferSettingsForm.querySelector("button[type=submit]");
  button.disabled = true;
  elements.transferSettingsMessage.className = "form-message";
  elements.transferSettingsMessage.textContent = "Saving transfer limits…";
  try {
    const settings = await api("/api/v1/settings/transfers", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        downloadLimitBytesPerSecond: Math.round(Number(elements.downloadLimit.value) * mebibyte),
        uploadLimitBytesPerSecond: Math.round(Number(elements.uploadLimit.value) * mebibyte),
      }),
    });
    renderTransferSettings(settings);
    elements.transferSettingsMessage.textContent = "Transfer limits saved and applied.";
    await refresh();
  } catch (error) {
    elements.transferSettingsMessage.className = "form-message error";
    elements.transferSettingsMessage.textContent = error.message;
  } finally {
    button.disabled = false;
  }
});
elements.soulseekSearchForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const button = elements.soulseekSearchForm.querySelector("button[type=submit]");
  button.disabled = true;
  button.textContent = "Searching…";
  elements.soulseekSearchMessage.className = "form-message";
  elements.soulseekSearchMessage.textContent = "Waiting for Soulseek peers. This usually takes 5–8 seconds…";
  elements.soulseekSearchCount.textContent = "Searching";
  try {
    const payload = await api("/api/v1/providers/soulseek/search", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        query: elements.soulseekQuery.value,
        limit: Number(elements.soulseekLimit.value),
      }),
    });
    const results = payload.results || [];
    renderSoulseekResults(results, payload.collections || [], Boolean(state.session?.permissions?.includes(permissions.soulseekAdd)));
    elements.soulseekSearchMessage.textContent = results.length
      ? `Found ${results.length} audio result${results.length === 1 ? "" : "s"} for “${payload.query}”.`
      : `No audio results found for “${payload.query}”.`;
  } catch (error) {
    elements.soulseekSearchMessage.className = "form-message error";
    elements.soulseekSearchMessage.textContent = error.message;
    elements.soulseekSearchCount.textContent = "Failed";
  } finally {
    button.disabled = false;
    button.textContent = "Search";
  }
});
elements.soulseekSearchResults.addEventListener("click", async (event) => {
  const button = event.target.closest("[data-add-soulseek], [data-preview-soulseek-album], [data-import-soulseek-album]");
  if (!button || button.disabled) return;
  const original = button.textContent;
  button.disabled = true;
  const preview = button.hasAttribute("data-preview-soulseek-album");
  const album = button.hasAttribute("data-import-soulseek-album");
  button.textContent = preview ? "Loading…" : "Adding…";
  elements.soulseekSearchMessage.className = "form-message";
  try {
    if (preview) {
      const result = await api(`/api/v1/providers/soulseek/albums/${encodeURIComponent(button.dataset.sourceId)}`);
      renderSoulseekAlbumPreview(button.closest(".search-result"), result, button.dataset.sourceId);
      button.textContent = "Preview loaded";
      elements.soulseekSearchMessage.textContent = `Found ${result.tracks.length} tracks in “${result.name}”. Review them before importing.`;
      return;
    }
    const result = await api(`/api/v1/providers/soulseek/${album ? "albums" : "tracks"}/${encodeURIComponent(button.dataset.sourceId)}`, { method: "POST" });
    button.textContent = "Added";
    elements.soulseekSearchMessage.textContent = album
      ? `Added ${result.tracks} tracks from “${result.name}”. Audio stays remote until you press play.`
      : `Added “${result.title}” to ${result.album || "the library"}. Play it from any OpenSubsonic client to start downloading.`;
  } catch (error) {
    button.disabled = false;
    button.textContent = original;
    elements.soulseekSearchMessage.className = "form-message error";
    elements.soulseekSearchMessage.textContent = error.message;
  }
});
elements.downloads.addEventListener("click", async (event) => {
  const button = event.target.closest("[data-download-action]");
  if (!button || button.disabled) return;
  const action = button.dataset.downloadAction;
  const id = encodeURIComponent(button.dataset.downloadId);
  button.disabled = true;
  button.textContent = action === "cancel" ? "Cancelling…" : "Retrying…";
  try {
    await api(action === "cancel" ? `/api/v1/downloads/${id}` : `/api/v1/downloads/${id}/retry`, {
      method: action === "cancel" ? "DELETE" : "POST",
    });
    await refresh();
  } catch (error) {
    button.disabled = false;
    button.textContent = action === "cancel" ? "Cancel" : "Retry";
    elements.loginError.textContent = error.message;
  }
});
elements.navigation.addEventListener("click", (event) => {
  const item = event.target.closest("[data-page]");
  if (!item || item.hidden) return;
  activatePage(item.dataset.page);
});
elements.logout.addEventListener("click", () => {
  window.clearTimeout(state.refreshTimer);
  showDashboard(false);
  state.authorization = "";
  sessionStorage.removeItem("peerphonic.authorization");
  elements.password.value = "";
});

elements.magnetForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const button = elements.magnetForm.querySelector("button[type=submit]");
  button.disabled = true;
  elements.importMessage.className = "form-message";
  elements.importMessage.textContent = "Adding magnet…";
  try {
    const job = await api("/api/v1/torrents/magnet", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ magnet: elements.magnetURI.value }),
    });
    elements.magnetForm.reset();
    elements.importMessage.textContent = job.state === "ready" ? "Source already imported."
      : job.state === "scanning" ? scanPendingMessage : "Magnet accepted. See Recent imports for progress.";
    await refresh();
  } catch (error) {
    elements.importMessage.className = "form-message error";
    elements.importMessage.textContent = error.message;
  } finally {
    button.disabled = false;
  }
});

elements.torrentForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const file = elements.torrentFile.files[0];
  if (!file) return;
  const button = elements.torrentForm.querySelector("button[type=submit]");
  button.disabled = true;
  elements.importMessage.className = "form-message";
  elements.importMessage.textContent = `Uploading ${file.name}…`;
  try {
    const result = await api("/api/v1/torrents", {
      method: "POST",
      headers: { "Content-Type": "application/x-bittorrent" },
      body: file,
    });
    elements.torrentForm.reset();
    elements.importMessage.textContent = result.jobId ? scanPendingMessage
      : `Imported ${result.name || file.name} (${result.tracks || 0} tracks).`;
    if (result.warnings) elements.importMessage.textContent += ` ${scanWarnings(result.warnings)}.`;
    await refresh();
  } catch (error) {
    elements.importMessage.className = "form-message error";
    elements.importMessage.textContent = error.message;
    if (error.status >= 500) refresh();
  } finally {
    button.disabled = false;
  }
});

elements.userForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const button = elements.userForm.querySelector("button[type=submit]");
  button.disabled = true;
  elements.userMessage.className = "form-message";
  elements.userMessage.textContent = "Creating user…";
  try {
    const created = await api("/api/v1/users", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        username: elements.newUsername.value,
        password: elements.newPassword.value,
        role: elements.newUserRole.value,
        permissions: [],
      }),
    });
    elements.userForm.reset();
    elements.userMessage.textContent = `Created ${created.username}.`;
    await refresh();
  } catch (error) {
    elements.userMessage.className = "form-message error";
    elements.userMessage.textContent = error.message;
  } finally {
    button.disabled = false;
  }
});

elements.users.addEventListener("click", async (event) => {
  const button = event.target.closest("button[data-user-action]");
  if (!button || button.disabled) return;
  const { userAction, username } = button.dataset;
  let options;
  if (userAction === "password") {
    const password = window.prompt(`New password for ${username} (8–72 bytes):`);
    if (password == null) return;
    options = {
      path: `/api/v1/users/${encodeURIComponent(username)}/password`,
      request: { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ password }) },
    };
  } else {
    if (!window.confirm(`Delete user “${username}”? Their personal library data will be kept.`)) return;
    options = { path: `/api/v1/users/${encodeURIComponent(username)}`, request: { method: "DELETE" } };
  }
  button.disabled = true;
  elements.userMessage.className = "form-message";
  try {
    await api(options.path, options.request);
    elements.userMessage.textContent = userAction === "password" ? `Password updated for ${username}.` : `Deleted ${username}.`;
    await refresh();
  } catch (error) {
    elements.userMessage.className = "form-message error";
    elements.userMessage.textContent = error.message;
    button.disabled = false;
  }
});

elements.users.addEventListener("change", async (event) => {
  const checkbox = event.target.closest("input[data-permission]");
  if (!checkbox) return;
  const row = checkbox.closest("article[data-user]");
  const username = row.dataset.user;
  const assigned = [...row.querySelectorAll("input[data-permission]:checked")].map((item) => item.dataset.permission);
  row.querySelectorAll("input[data-permission]").forEach((item) => { item.disabled = true; });
  elements.userMessage.className = "form-message";
  elements.userMessage.textContent = `Updating permissions for ${username}…`;
  try {
    await api(`/api/v1/users/${encodeURIComponent(username)}/permissions`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ permissions: assigned }),
    });
    elements.userMessage.textContent = `Permissions updated for ${username}.`;
    await refresh();
  } catch (error) {
    elements.userMessage.className = "form-message error";
    elements.userMessage.textContent = error.message;
    await refresh();
  }
});

elements.artistAliasForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const aliasID = elements.artistAliasSource.value;
  const targetID = elements.artistAliasTarget.value;
  elements.catalogMessage.className = "form-message";
  if (!aliasID || !targetID || aliasID === targetID) {
    elements.catalogMessage.className = "form-message error";
    elements.catalogMessage.textContent = "Choose two different artists.";
    return;
  }
  const button = elements.artistAliasForm.querySelector("button[type=submit]");
  button.disabled = true;
  try {
    await api(`/api/v1/catalog/artist-aliases/${encodeURIComponent(aliasID)}`, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ targetId: targetID }),
    });
    elements.catalogMessage.textContent = "Artist alias saved. Music clients will see one artist after synchronization.";
    await refresh();
  } catch (error) {
    elements.catalogMessage.className = "form-message error";
    elements.catalogMessage.textContent = error.message;
  } finally {
    button.disabled = false;
  }
});

elements.prefetchForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const button = elements.prefetchForm.querySelector("button[type=submit]");
  button.disabled = true;
  elements.prefetchMessage.className = "form-message";
  elements.prefetchMessage.textContent = "Adding music to the background cache queue…";
  try {
    const result = await api(`/api/v1/cache/${elements.prefetchType.value}/${encodeURIComponent(elements.prefetchID.value.trim())}`, {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ pinned: elements.prefetchPinned.checked }),
    });
    const count = result?.tracks;
    elements.prefetchMessage.textContent = count ? `Queued ${count} tracks.` : "Track queued for caching.";
    elements.prefetchForm.reset();
    await refresh();
  } catch (error) {
    elements.prefetchMessage.className = "form-message error";
    elements.prefetchMessage.textContent = error.message;
  } finally {
    button.disabled = false;
  }
});

elements.unpinTrack.addEventListener("click", async () => {
  const id = elements.prefetchID.value.trim();
  if (!id || elements.prefetchType.value !== "tracks") {
    elements.prefetchMessage.className = "form-message error";
    elements.prefetchMessage.textContent = "Enter a track ID and select Track.";
    return;
  }
  elements.unpinTrack.disabled = true;
  try {
    await api(`/api/v1/cache/tracks/${encodeURIComponent(id)}/pin`, {
      method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ pinned: false }),
    });
    elements.prefetchMessage.className = "form-message";
    elements.prefetchMessage.textContent = "Track is no longer protected from eviction.";
  } catch (error) {
    elements.prefetchMessage.className = "form-message error";
    elements.prefetchMessage.textContent = error.message;
  } finally {
    elements.unpinTrack.disabled = false;
  }
});

elements.artistAliases.addEventListener("click", async (event) => {
  const button = event.target.closest("[data-delete-artist-alias]");
  if (!button) return;
  button.disabled = true;
  try {
    await api(`/api/v1/catalog/artist-aliases/${encodeURIComponent(button.dataset.deleteArtistAlias)}`, { method: "DELETE" });
    elements.catalogMessage.textContent = "Artist alias removed.";
    await refresh();
  } catch (error) {
    button.disabled = false;
    elements.catalogMessage.className = "form-message error";
    elements.catalogMessage.textContent = error.message;
  }
});

elements.trackMetadataForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const payload = {};
  for (const [key, selector] of Object.entries({
    title: "#metadata-title", artist: "#metadata-artist", album: "#metadata-album",
    albumArtist: "#metadata-album-artist", genre: "#metadata-genre",
  })) {
    const value = elements.trackMetadataForm.querySelector(selector).value.trim();
    if (value) payload[key] = value;
  }
  for (const [key, selector] of Object.entries({
    year: "#metadata-year", trackNumber: "#metadata-track-number", discNumber: "#metadata-disc-number",
  })) {
    const value = elements.trackMetadataForm.querySelector(selector).value;
    if (value !== "") payload[key] = Number(value);
  }
  if (!Object.keys(payload).length) {
    elements.catalogMessage.className = "form-message error";
    elements.catalogMessage.textContent = "Enter at least one metadata value.";
    return;
  }
  const button = elements.trackMetadataForm.querySelector("button[type=submit]");
  button.disabled = true;
  try {
    await api(`/api/v1/catalog/tracks/${encodeURIComponent(elements.metadataTrackID.value.trim())}`, {
      method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload),
    });
    elements.catalogMessage.className = "form-message";
    elements.catalogMessage.textContent = "Track metadata updated.";
    elements.trackMetadataForm.reset();
    await refresh();
  } catch (error) {
    elements.catalogMessage.className = "form-message error";
    elements.catalogMessage.textContent = error.message;
  } finally {
    button.disabled = false;
  }
});

elements.sources.addEventListener("click", async (event) => {
  const button = event.target.closest("button[data-action]");
  if (!button) return;
  const { action, name } = button.dataset;
  const id = button.closest("[data-source-id]").dataset.sourceId;
  let path = `/api/v1/torrents/${encodeURIComponent(id)}/${action}`;
  let method = "POST";
  if (action === "remove") {
    if (!window.confirm(`Remove “${name || id}” from the library? Cached audio will be kept.`)) return;
    path = `/api/v1/torrents/${encodeURIComponent(id)}`;
    method = "DELETE";
  }
  button.disabled = true;
  try {
    await api(path, { method });
    await refresh();
  } catch (error) {
    window.alert(error.message);
    button.disabled = false;
  }
});

if (state.authorization) refresh();
else showDashboard(false);
