const statusChip = document.querySelector("#status");
const setup = document.querySelector("#setup");
const setupStart = document.querySelector("#setup-start");
const setupHelp = document.querySelector("#setup-help");
const pairForm = document.querySelector("#pair-form");
const pairStart = document.querySelector("#pair-start");
const pairFinish = document.querySelector("#pair-finish");
const pairCancel = document.querySelector("#pair-cancel");
const code = document.querySelector("#code");
const feedback = document.querySelector("#feedback");
const controls = document.querySelectorAll("[data-action]");
const labels = {
  loading: "Connecting",
  unpaired: "Unpaired",
  pairing: "Pairing",
  connected: "Connected",
  offline: "TV offline",
  unreachable: "Server offline",
};

let state = "loading";
let setupBusy = false;
let pendingCommands = 0;
let revision = 0;
let checking = false;
let commandQueue = Promise.resolve();

function showError(message = "") {
  feedback.textContent = message;
  feedback.hidden = !message;
}

function render() {
  setup.hidden = !["unpaired", "pairing", "offline"].includes(state);
  setupStart.hidden = state === "pairing";
  pairForm.hidden = state !== "pairing";
  setupHelp.textContent = state === "offline"
    ? "Wake the TV if it is asleep. If it stays offline while on, check its IP or pair again."
    : "Pair this remote using the code shown on your TV.";
  pairStart.textContent = state === "offline" ? "Pair again" : "Pair TV";
  pairStart.disabled = pairFinish.disabled = pairCancel.disabled = setupBusy;
  for (const button of controls) {
    button.disabled = state !== "connected" || setupBusy;
  }
}

function update(data) {
  state = data.state;
  statusChip.dataset.state = state;
  statusChip.textContent = state === "connected" && data.on === false ? "Standby" : labels[state];
  render();
}

async function request(operation, payload) {
  const options = payload === undefined ? {} : {
    method: "POST",
    headers: {"Content-Type": "application/json"},
    body: JSON.stringify(payload),
  };
  let response;
  try {
    response = await fetch("/api/" + operation, options);
  } catch {
    throw new Error("Can’t reach the remote server. Check your Wi-Fi connection.");
  }
  if (!response.headers.get("Content-Type")?.includes("application/json")) {
    throw new Error("The remote server could not complete the request.");
  }
  const data = await response.json();
  if (!response.ok) throw new Error(data.error || "The request failed.");
  return data;
}

async function refresh() {
  if (checking || setupBusy || pendingCommands || document.hidden) return;
  checking = true;
  const before = revision;
  try {
    const data = await request("status");
    if (before === revision) {
      if (state === "unreachable") showError();
      update(data);
    }
  } catch (error) {
    if (before === revision) {
      update({state: "unreachable"});
      showError(error.message);
    }
  } finally {
    checking = false;
  }
}

async function setupRequest(operation, payload = {}) {
  if (setupBusy) return;
  revision += 1;
  setupBusy = true;
  showError();
  render();
  try {
    update(await request(operation, payload));
    if (operation === "pair-start") {
      code.value = "";
    }
  } catch (error) {
    showError(error.message);
  } finally {
    setupBusy = false;
    render();
    if (operation === "pair-start" && state === "pairing") code.focus();
    await refresh();
  }
}

pairStart.addEventListener("click", () => setupRequest("pair-start"));
pairCancel.addEventListener("click", () => setupRequest("pair-cancel"));
pairForm.addEventListener("submit", (event) => {
  event.preventDefault();
  setupRequest("pair-finish", {code: code.value.trim()});
});

for (const button of controls) {
  button.addEventListener("click", () => {
    if (state !== "connected" || pendingCommands >= 8) return;
    pendingCommands += 1;
    revision += 1;
    commandQueue = commandQueue.then(async () => {
      try {
        if (state === "connected") {
          showError();
          update(await request("command", {action: button.dataset.action}));
        }
      } catch (error) {
        showError(error.message);
        update({state: "offline"});
      } finally {
        pendingCommands -= 1;
      }
    });
  });
}

refresh();
setInterval(refresh, 4000);
document.addEventListener("visibilitychange", refresh);
