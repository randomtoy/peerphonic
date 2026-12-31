function createDiscoverySettings({ api, defaultsEditor, onSaved }) {
  const endpoint = "/api/v1/settings/discovery";
  const managedID = "managed-jackett";
  const trackerTimeoutMs = 160_000;
  const trackerPath = "/managed-jackett/rutracker";
  const panel = document.querySelector("#indexer-settings");
  const list = panel.querySelector("#indexer-connections");
  const reload = panel.querySelector("#reload-indexers");
  const add = panel.querySelector("#add-connection");
  const defaults = panel.querySelector("#edit-defaults");
  const dialog = panel.querySelector("dialog");
  const form = dialog.querySelector("form");
  const fields = form.querySelector("fieldset");
  const submit = form.querySelector("[type=submit]");
  const cancel = form.querySelector("#cancel-indexer");
  let page = null;
  let formRequest;

  function message(text, error = false, target = dialog.open ? dialog.querySelector(".form-message") : panel.querySelector("#indexer-message")) {
    target.textContent = text;
    target.classList.toggle("error", error);
  }

  function write(path, method, data, signal) {
    return api(endpoint + path, { method, signal, headers: { "Content-Type": "application/json" }, body: JSON.stringify(data) });
  }

  function element(tag, text, className = "") {
    const node = document.createElement(tag);
    node.textContent = text;
    node.className = className;
    return node;
  }

  function action(label, handler, style = "secondary") {
    const button = element("button", label, "button " + style);
    button.type = "button";
    button.onclick = handler;
    return button;
  }

  function stateLabel(value) {
    return (value || "unknown").replaceAll("_", " ");
  }

  function renderIndexers(status) {
    const details = document.createElement("details");
    const items = status.indexers;
    const issues = items.filter(item => [item.state, item.tracker].some(s => s && !["unknown", "available"].includes(s)));
    const label = items.length + (items.length === 1 ? " indexer" : " indexers");
    details.append(element("summary", issues.length ? label + " · " + issues.length + " with issues" : label, issues.length ? "issue" : ""));
    for (const item of items) {
      const info = element("p", item.id + " · API " + stateLabel(item.state) + " · Tracker " + stateLabel(item.tracker), "source-meta");
      const caps = item.capabilities;
      if (caps) {
        const modes = ["text", "music", "artist", "album", "book", "author", "title"].filter(key => caps[key]);
        if (modes.length) info.append(element("span", "Search · " + modes.join(", ")));
        if (caps.categories?.length) info.append(element("span", "Categories · " + caps.categories.join(", ")));
      }
      details.append(info);
    }
    return details;
  }

  function renderConnection(connection) {
    const { id, name, disabled, indexers } = connection;
    const managed = id === managedID;
    const status = page.statuses.get(id) || {};
    const checking = page.checking.has(id) || status.checking;
    const row = element("article", "", "source-row");
    row.dataset.id = id;
    const copy = element("div", "", "source-copy");
    const actions = element("div", "", "source-actions");
    row.append(copy, actions);
    copy.append(element("h3", name));
    if (!managed) {
      const provider = connection.provider === "jackett" ? "Jackett" : "Prowlarr";
      copy.append(element("p", provider + " · " + connection.timeoutSeconds + "s · " + connection.url, "source-meta"));
    }
    if (disabled) {
      copy.append(element("p", managed ? "Disabled · Enable the optional sidecar in the server configuration." : "Disabled", "source-meta"));
    } else {
      const health = element("p", "", "source-meta");
      if (checking) {
        health.textContent = "Checking…";
      } else {
        for (const [label, value] of [["Server", status.server], ["Authorization", status.authorization]]) {
          const issue = value && !["unknown", "available"].includes(value);
          health.append(element("span", label + " " + stateLabel(value), issue ? "issue" : ""));
        }
        if (status.checkedAt) health.append(element("time", new Date(status.checkedAt).toLocaleString()));
      }
      copy.append(health, element("p", indexers?.length ? "Selected · " + indexers.map(i => i.id).join(", ") : "All advertised indexers", "source-meta"));
      if (status.indexers?.length) copy.append(renderIndexers(status));
      const check = action("Check", () => checkConnection(page, id));
      check.disabled = Boolean(checking);
      actions.append(check);
    }
    if (managed) {
      if (!disabled) {
        const excluded = page.configured && indexers?.length && !indexers.some(item => item.id === "rutracker");
        const label = excluded ? "configured but excluded from search" : page.trackerStatus;
        copy.append(element("p", "RuTracker · " + label, excluded ? "source-meta issue" : "source-meta"));
        actions.append(action("Select indexers", () => editConnection(connection)),
          action("Configure RuTracker", () => configureTracker(page)));
      }
    } else {
      actions.append(action("Edit", () => editConnection(connection)),
        action(disabled ? "Enable" : "Disable", () => updateConnection({ ...connection, disabled: !disabled })),
        action("Remove", () => {
          if (window.confirm("Remove " + name + " and its stored API key?")) {
            save({ connections: page.settings.connections.filter(c => c.id !== id) });
          }
        }, "danger"));
    }
    return row;
  }

  function render() {
    const settings = page.settings;
    const expanded = new Set([...list.querySelectorAll("details[open]")].map(node => node.closest("article").dataset.id));
    const managed = { id: managedID, name: "Managed Jackett", disabled: !settings.jackettEnabled, indexers: settings.jackettIndexers };
    list.replaceChildren(...[managed, ...(settings.connections || [])].map(renderConnection));
    for (const details of list.querySelectorAll("details")) details.open = expanded.has(details.closest("article").dataset.id);
    for (const button of list.querySelectorAll("button")) button.disabled ||= page.saving;
    add.disabled = defaults.disabled = reload.disabled = page.saving;
  }

  async function statuses(current) {
    clearTimeout(current.timer);
    const request = ++current.request;
    try {
      const rows = await api(endpoint + "/status");
      if (page !== current || request !== current.request) return;
      current.statuses = new Map(rows.map(row => [row.connectionId, row]));
      render();
      if (rows.some(row => row.checking)) current.timer = setTimeout(() => statuses(current), 1000);
    } catch {
      if (page === current && request === current.request) {
        message("Could not read connection status. Reload to retry.", true, panel.querySelector("#indexer-message"));
      }
    }
  }

  async function checkConnection(current, connectionId) {
    current.checking.add(connectionId);
    render();
    try {
      await write("/check", "POST", { connectionId });
    } catch (error) {
      if (page === current && !dialog.open) message(error.message, true);
    } finally {
      current.checking.delete(connectionId);
      if (page === current) {
        render();
        statuses(current);
      }
    }
  }

  async function trackerStatus(current) {
    const request = ++current.trackerRequest;
    try {
      const result = await api(endpoint + trackerPath);
      if (current !== page || request !== current.trackerRequest) return;
      current.configured = result.configured;
      current.trackerStatus = result.configured ? "configured" : "not configured";
    } catch {
      if (current !== page || request !== current.trackerRequest) return;
      current.configured = false;
      current.trackerStatus = "configuration unavailable";
    }
    render();
  }

  function configureTracker(current) {
    const refresh = action("New login form", prepare, "ghost");
    fields.append(template("rutracker-fields"), refresh);
    const { username, password, captchaText } = form.elements;
    const image = fields.querySelector("img");
    let challenge;
    openEditor("Configure RuTracker", "Test and save", connect);
    prepare();

    function resetChallenge() {
      challenge = null;
      submit.disabled = true;
      password.value = captchaText.value = "";
      image.removeAttribute("src");
      captchaText.disabled = captchaText.closest("label").hidden = true;
    }

    function setupError(error, submitted = false) {
      let advice = "";
      if (submitted && (!error.status || [500, 504].includes(error.status))) {
        advice = " Close this form and check the configuration before retrying.";
      } else if (![503, 504].includes(error.status) && !(submitted && error.status === 400)) {
        advice = " Request a new login form to retry.";
      }
      message(error.message + "." + advice, true);
    }

    async function prepare() {
      resetChallenge();
      fields.disabled = true;
      message("Requesting a login form from Jackett…");
      const request = new AbortController();
      formRequest = request;
      const hint = setTimeout(() => {
        if (fields.contains(refresh)) message("Waiting for RuTracker. A browser check can take up to two minutes. You can cancel.");
      }, 5000);
      const deadline = setTimeout(() => request.abort(), trackerTimeoutMs);
      try {
        const data = await write(trackerPath + "/setup", "POST", {}, request.signal);
        if (!fields.contains(refresh)) return;
        if (data.captchaImage) {
          if (!/^data:image\/(png|jpeg|gif);base64,/i.test(data.captchaImage)) throw new Error("Unsupported CAPTCHA image.");
          image.src = data.captchaImage;
          captchaText.disabled = captchaText.closest("label").hidden = false;
          captchaText.required = true;
        }
        challenge = data;
        submit.disabled = fields.disabled = false;
        message("Valid until " + new Date(data.expiresAt).toLocaleTimeString() + ".");
        username.focus();
      } catch (error) {
        if (!fields.contains(refresh)) return;
        fields.disabled = false;
        if (request.signal.aborted) {
          message("Login form timed out. Check the connection to Jackett and FlareSolverr.", true);
        } else {
          setupError(error);
        }
      } finally {
        clearTimeout(hint);
        clearTimeout(deadline);
        if (formRequest === request) formRequest = null;
      }
    }

    async function connect() {
      if (!challenge) return;
      const body = { setupId: challenge.setupId, username: username.value.trim(), password: password.value };
      if (challenge.captchaImage) body.captchaText = captchaText.value.trim();
      password.value = captchaText.value = "";
      busy(true);
      message("Testing RuTracker credentials in Jackett. This can take up to two and a half minutes…");
      const request = new AbortController();
      const deadline = setTimeout(() => request.abort(), trackerTimeoutMs);
      try {
        await write(trackerPath, "PUT", body, request.signal);
      } catch (error) {
        if (page !== current) return;
        busy(false);
        if (error.status !== 400) {
          resetChallenge();
          trackerStatus(current);
          statuses(current);
        }
        setupError(request.signal.aborted ? new Error("RuTracker login test timed out") : error, true);
        return;
      } finally {
        clearTimeout(deadline);
      }
      if (page !== current) return;
      // A successful login advances the settings version, including any
      // external edits made while this form was open.
      load(true);
    }
  }

  function closeEditor() {
    formRequest?.abort();
    dialog.close();
    fields.replaceChildren();
    form.onsubmit = null;
  }

  function openEditor(title, saveLabel, handler) {
    dialog.querySelector("h3").textContent = title;
    submit.textContent = saveLabel;
    submit.disabled = cancel.disabled = fields.disabled = false;
    form.onsubmit = event => {
      event.preventDefault();
      if (page.saving || submit.disabled) return;
      try {
        handler();
      } catch (error) {
        message(error.message, true);
      }
    };
    dialog.showModal();
    message("");
  }

  function busy(value) {
    page.saving = value;
    submit.disabled = cancel.disabled = fields.disabled = value;
    render();
  }

  async function save(changes) {
    const current = page;
    const { version, connections, jackettIndexers, filters } = current.settings;
    busy(true);
    message("Saving…");
    try {
      const saved = await write("", "PUT", { version, connections: connections || [], jackettIndexers, filters, ...changes });
      if (current !== page) return;
      current.settings = saved;
      current.statuses.clear();
      closeEditor();
      onSaved(saved.filters);
      message("Settings saved.");
      statuses(current);
    } catch (error) {
      if (current === page) {
        message(error.status === 409 ? "Settings changed elsewhere. Reload the settings before trying again." : error.message, true);
      }
    } finally {
      if (current === page) busy(false);
    }
  }

  function updateConnection(connection) {
    const all = page.settings.connections || [];
    save({ connections: connection.id ? all.map(c => c.id === connection.id ? connection : c) : [...all, connection] });
  }

  function template(id) {
    return panel.querySelector("#" + id).content.cloneNode(true);
  }

  function addIndexer(indexer = {}) {
    const row = template("indexer-row").firstElementChild;
    row.querySelector("[name=indexerId]").value = indexer.id || "";
    row.querySelector("[name=priority]").value = indexer.priority || 0;
    row.querySelector("[name=categories]").value = (indexer.categories || []).join(", ");
    row.querySelector("button").onclick = () => row.remove();
    fields.querySelector("#indexer-rows").append(row);
    return row;
  }

  function readIndexers() {
    const ids = new Set();
    return [...fields.querySelectorAll(".indexer-row")].map(row => {
      const id = row.querySelector("[name=indexerId]").value.trim();
      if (!id || ids.has(id)) throw new Error("Enter a unique ID for each indexer.");
      ids.add(id);
      const priority = row.querySelector("[name=priority]").valueAsNumber;
      const raw = row.querySelector("[name=categories]").value.trim();
      const categories = raw ? raw.split(",").map(value => value.trim()) : [];
      if (categories.some(value => !/^\d+$/.test(value) || !Number.isSafeInteger(Number(value)) || Number(value) < 1)) {
        throw new Error("Categories must be positive integers separated by commas.");
      }
      return { id, priority, categories: categories.map(Number) };
    });
  }

  function editConnection(connection = {}) {
    const managed = connection.id === managedID;
    const inputs = form.elements;
    if (!managed) {
      fields.append(template("connection-fields"));
      inputs.displayName.value = connection.name || "";
      inputs.provider.value = connection.provider || "jackett";
      inputs.url.value = connection.url || "";
      inputs.timeoutSeconds.value = connection.timeoutSeconds || 15;
      const keyRequired = () => {
        inputs.url.placeholder = inputs.provider.value === "jackett"
          ? "https://jackett.example/api/v2.0/indexers/all/results/torznab"
          : "https://prowlarr.example/1/api";
        inputs.apiKey.required = inputs.url.value.trim() !== connection.url || inputs.provider.value !== connection.provider;
        inputs.apiKey.placeholder = inputs.apiKey.required ? "Required" : "Leave blank to keep key";
      };
      inputs.url.oninput = inputs.provider.onchange = keyRequired;
      keyRequired();
    }
    fields.append(template("indexer-fields"));
    const options = fields.querySelector("#indexer-options");
    for (const item of page.statuses.get(connection.id)?.indexers || []) options.append(new Option(item.id, item.id));
    fields.querySelector("#add-indexer").onclick = () => addIndexer().querySelector("input").focus();
    for (const indexer of connection.indexers || []) addIndexer(indexer);
    const title = managed ? connection.name : connection.id ? "Edit connection" : "Add connection";
    openEditor(title, "Save changes", () => {
      const indexers = readIndexers();
      if (managed) return save({ jackettIndexers: indexers });
      const edited = { ...connection, name: inputs.displayName.value.trim(), provider: inputs.provider.value,
        url: inputs.url.value.trim(), timeoutSeconds: inputs.timeoutSeconds.valueAsNumber, indexers };
      if (inputs.apiKey.value) edited.apiKey = inputs.apiKey.value;
      inputs.apiKey.value = "";
      updateConnection(edited);
    });
  }

  async function load(trackerSaved = false) {
    deactivate();
    const current = { request: 0, trackerRequest: 0, trackerStatus: "reading configuration…", checking: new Set(), statuses: new Map(), saving: false };
    page = current;
    reload.disabled = true;
    message("Loading connections…");
    try {
      const settings = await api(endpoint);
      if (current !== page) return;
      current.settings = settings;
      render();
      if (settings.jackettEnabled) trackerStatus(current);
      if (trackerSaved) {
        onSaved(settings.filters);
        message("RuTracker login tested and saved.");
        if (settings.jackettEnabled) checkConnection(current, managedID);
      } else {
        message("");
      }
      statuses(current);
    } catch (error) {
      if (current !== page) return;
      reload.disabled = false;
      if (trackerSaved) onSaved({});
      message(trackerSaved ? "RuTracker was saved. Reload to see the updated settings." : error.message, true);
    }
  }

  function deactivate() {
    if (page) clearTimeout(page.timer);
    page = null;
    closeEditor();
    list.replaceChildren();
    add.disabled = defaults.disabled = true;
  }

  reload.onclick = () => load();
  add.onclick = () => editConnection();
  defaults.onclick = () => {
    const read = defaultsEditor(fields, page.settings.filters);
    openEditor("Search defaults", "Save changes", () => {
      const filters = read();
      if (filters) save({ filters });
    });
  };
  cancel.onclick = closeEditor;
  dialog.oncancel = event => {
    event.preventDefault();
    if (!page.saving) closeEditor();
  };
  return active => {
    if (active && !page) load();
    if (!active && page) deactivate();
  };
}
