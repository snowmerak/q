const THEME_KEY = "q-ui-theme";
const THEME_CYCLE = { system: "light", light: "dark", dark: "system" };
const THEME_LABELS = { system: "Auto", light: "Light", dark: "Dark" };
const systemTheme = window.matchMedia("(prefers-color-scheme: dark)");
const themeToggle = document.querySelector("#theme-toggle");

function readStoredTheme() {
  try {
    const val = window.localStorage.getItem(THEME_KEY);
    if (val === "light" || val === "dark" || val === "system") return val;
  } catch {
    // Storage can be restricted in embedded webviews.
  }
  return "system";
}

let themePref = readStoredTheme();

function applyTheme() {
  const dark = themePref === "dark" || (themePref === "system" && systemTheme.matches);
  document.documentElement.classList.toggle("dark", dark);
  document.documentElement.classList.toggle("light", !dark);
  document.documentElement.style.colorScheme = dark ? "dark" : "light";
  if (themeToggle) {
    themeToggle.textContent = `Theme: ${THEME_LABELS[themePref]}`;
    themeToggle.title = `Theme: ${THEME_LABELS[themePref]} (click to switch)`;
  }
}

applyTheme();
systemTheme.addEventListener("change", () => {
  if (themePref === "system") applyTheme();
});
themeToggle?.addEventListener("click", () => {
  themePref = THEME_CYCLE[themePref] ?? "system";
  try {
    window.localStorage.setItem(THEME_KEY, themePref);
  } catch {
    // Ignore storage errors.
  }
  applyTheme();
});

const list = document.querySelector("#sessions");
const form = document.querySelector("#create-session");
const loading = document.querySelector("#loading");
const statusMessage = document.querySelector("#status");
const errorMessage = document.querySelector("#error");
const pending = new Map();
let sessions = [];
let listVersion = 0;
let lastRender = "";
let listError = false;

const stateLabels = { stopped: "Stopped", starting: "Starting…", running: "Running", stopping: "Stopping…" };

async function request(path, options) {
  const response = await fetch(path, options);
  if (!response.ok) {
    const payload = await response.json().catch(() => ({}));
    throw new Error(payload.error || `Request failed (${response.status})`);
  }
  return response;
}

function post(path, body) {
  return request(path, {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-Q-Launcher": "1" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
}

function showError(message = "") {
  errorMessage.textContent = message;
  errorMessage.hidden = message === "";
}

function actionButton(session, action, label, enabled) {
  const button = document.createElement("button");
  button.type = "button";
  button.textContent = label;
  button.dataset.id = session.id;
  button.dataset.action = action;
  const working = pending.get(session.id) === action;
  button.disabled = !enabled && !working;
  if (working) button.setAttribute("aria-disabled", "true");
  button.setAttribute("aria-label", `${label} ${session.id}`);
  if ((enabled || working) && action !== "stop") button.classList.add("primary");
  if (enabled) button.addEventListener("click", () => changeSession(session.id, action));
  return button;
}

function render() {
  const key = JSON.stringify([sessions, [...pending]]);
  if (key === lastRender) return;
  lastRender = key;
  const focused = list.contains(document.activeElement) ? document.activeElement.dataset : null;
  list.replaceChildren();
  for (const session of sessions) {
    const row = document.createElement("li");
    row.className = "session";
    const identity = document.createElement("div");
    identity.className = "identity";
    const name = document.createElement("strong");
    name.textContent = session.id === "default" ? "Default" : session.id;
    const details = document.createElement("p");
    details.className = "details";
    const action = pending.get(session.id);
    const state = action === "run" ? "starting" : action === "stop" ? "stopping" : session.state;
    details.dataset.state = state;
    details.textContent = session.url ? `${stateLabels[state]} · ${session.url}` : stateLabels[state];
    identity.append(name, details);
    if (session.error && state === "stopped") {
      const error = document.createElement("p");
      error.className = "details error";
      error.textContent = session.error;
      identity.append(error);
    }
    const actions = document.createElement("div");
    actions.className = "actions";
    actions.append(
      actionButton(session, "run", "Run", !action && state === "stopped"),
      actionButton(session, "open", "Open", !action && state === "running"),
      actionButton(session, "stop", "Stop", !action && state === "running"),
    );
    row.append(identity, actions);
    list.append(row);
    if (focused?.id === session.id) {
      const buttons = [...actions.querySelectorAll("button:not(:disabled)")];
      (buttons.find((button) => button.dataset.action === focused.action) ?? buttons[0])?.focus();
    }
  }
}

async function refresh() {
  const version = ++listVersion;
  try {
    const response = await request("/work-sessions");
    const next = await response.json();
    if (version !== listVersion) return;
    sessions = next;
    if (listError) showError();
    listError = false;
    render();
  } catch (error) {
    if (version !== listVersion) return;
    showError(error.message);
    listError = true;
  } finally {
    if (version === listVersion) loading.hidden = true;
  }
}

async function changeSession(id, action) {
  if (pending.has(id)) return;
  pending.set(id, action);
  statusMessage.textContent = "";
  showError();
  render();
  try {
    await post(`/work-sessions/${encodeURIComponent(id)}/${action}`);
    if (action === "run") statusMessage.textContent = `${id} is running.`;
    if (action === "stop") statusMessage.textContent = `${id} stopped.`;
  } catch (error) {
    showError(error.message);
  } finally {
    await refresh();
    pending.delete(id);
    render();
  }
}

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  const submit = form.querySelector("button[type=submit]");
  const input = Object.fromEntries(new FormData(form));
  submit.disabled = true;
  submit.textContent = "Creating…";
  statusMessage.textContent = "";
  showError();
  try {
    await post("/work-sessions", input);
    statusMessage.textContent = `Created ${input.id.trim()}.`;
    form.reset();
    await refresh();
    [...list.querySelectorAll('button[data-action="run"]')]
      .find((button) => button.dataset.id === input.id.trim())?.focus();
  } catch (error) {
    showError(error.message);
  } finally {
    submit.disabled = false;
    submit.textContent = "Create session";
  }
});

refresh();
setInterval(() => {
  if (!document.hidden) refresh();
}, 2500);
