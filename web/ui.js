function openParentTasks(task) {
  for (let parent = task.parentElement; parent; parent = parent.parentElement) {
    if (parent.matches("details.task-details")) {
      parent.open = true;
    }
  }
}

const localTimestampFormatter = new Intl.DateTimeFormat(undefined, {
  year: "numeric", month: "short", day: "numeric",
  hour: "numeric", minute: "2-digit", second: "2-digit", timeZoneName: "short",
});

function formatLocalTimestamps(root) {
  for (const timestamp of root.querySelectorAll("time.created-at[datetime]")) {
    const date = new Date(timestamp.getAttribute("datetime"));
    if (!Number.isNaN(date.getTime())) {
      timestamp.textContent = localTimestampFormatter.format(date);
    }
  }
}

formatLocalTimestamps(document);

const titleMeasure = document.createElement("canvas").getContext("2d");
const titleSegmenter = typeof Intl.Segmenter === "function"
  ? new Intl.Segmenter(undefined, { granularity: "grapheme" }) : null;
const titleResizeObserver = typeof ResizeObserver === "function"
  ? new ResizeObserver((entries) => {
    for (const entry of entries) fitTaskTitle(entry.target);
  }) : null;

function fitTaskTitle(name) {
  const fullTitle = name.getAttribute("title") || "";
  if (name.closest("details.task-details")?.open || !titleMeasure) {
    name.textContent = fullTitle;
    return;
  }
  const width = name.clientWidth - 2;
  const style = getComputedStyle(name);
  titleMeasure.font = `${style.fontWeight} ${style.fontSize} ${style.fontFamily}`;
  if (titleMeasure.measureText(fullTitle).width <= width) {
    name.textContent = fullTitle;
    return;
  }
  const letters = titleSegmenter
    ? Array.from(titleSegmenter.segment(fullTitle), (part) => part.segment)
    : Array.from(fullTitle);
  let low = 0;
  let high = Math.floor(letters.length / 2);
  while (low < high) {
    const count = Math.ceil((low + high) / 2);
    const candidate = letters.slice(0, count).join("") + "…" + letters.slice(-count).join("");
    if (titleMeasure.measureText(candidate).width <= width) low = count;
    else high = count - 1;
  }
  name.textContent = low
    ? letters.slice(0, low).join("") + "…" + letters.slice(-low).join("")
    : "…";
}

function fitTaskTitles(root) {
  titleResizeObserver?.disconnect();
  for (const name of root.querySelectorAll(".task-name")) {
    titleResizeObserver?.observe(name);
    fitTaskTitle(name);
  }
}

fitTaskTitles(document);
if (!titleResizeObserver) {
  window.addEventListener("resize", () => fitTaskTitles(document));
}

function openTaskIDs() {
  return Array.from(document.querySelectorAll("details.task-details[data-task-id]"))
    .filter((section) => section.open)
    .map((section) => section.dataset.taskId)
    .join(",");
}

document.addEventListener("toggle", (event) => {
  if (!(event.target instanceof Element) || !event.target.matches("details.task-details[data-task-id]")) return;
  const url = new URL(window.location.href);
  const hashTask = /^#task-[0-9]+$/.test(url.hash) ? document.getElementById(url.hash.slice(1)) : null;
  if (!event.target.open && hashTask && event.target.contains(hashTask)) {
    url.hash = "";
  }
  url.searchParams.set("open", openTaskIDs());
  window.history.replaceState(null, "", url.pathname + url.search + url.hash);
  requestAnimationFrame(() => fitTaskTitle(event.target.querySelector(".task-name")));
}, true);

const reactiveTaskActions = new Set([
  "/tasks/status", "/tasks/flag", "/tasks/schedule", "/tasks/url",
]);
let taskUpdatePending = false;

document.addEventListener("submit", (event) => {
  const form = event.target;
  if (!(form instanceof HTMLFormElement) || form.method.toLowerCase() !== "post") return;
  let field = form.querySelector('input[name="open"]');
  if (!field) {
    field = document.createElement("input");
    field.type = "hidden";
    field.name = "open";
    form.append(field);
  }
  field.value = openTaskIDs();

  if (reactiveTaskActions.has(new URL(form.action).pathname)) {
    event.preventDefault();
    if (!taskUpdatePending) updateTask(form);
  }
});

function showUpdateMessage(message, error = false) {
  let notice = document.getElementById("task-update-message");
  if (!notice) {
    notice = document.createElement("div");
    notice.id = "task-update-message";
    document.body.append(notice);
  }
  notice.className = error ? "task-update-message error" : "task-update-message";
  notice.setAttribute("role", error ? "alert" : "status");
  notice.textContent = message;
  clearTimeout(showUpdateMessage.timer);
  showUpdateMessage.timer = setTimeout(() => notice.remove(), 4000);
}

function updateMessage(form) {
  if (new URL(form.action).pathname !== "/tasks/status") return "Task updated.";
  const status = form.querySelector('input[name="status"]')?.value;
  return {
    todo: "Task moved to to do.",
    started: "Task started.",
    blocked: "Task blocked.",
    done: "Task completed.",
  }[status] || "Task updated.";
}

function replaceTaskView(nextMain, task) {
  const currentMain = document.querySelector("main");
  if (!currentMain) return;
  const oldScroll = window.scrollY;
  const taskRect = task?.getBoundingClientRect();
  const revealed = new Set(Array.from(currentMain.querySelectorAll('button[data-reveal-target][aria-expanded="true"]'))
    .map((button) => button.dataset.revealTarget));
  for (const button of nextMain.querySelectorAll("button[data-reveal-target]")) {
    if (!revealed.has(button.dataset.revealTarget)) continue;
    const panel = nextMain.querySelector("#" + button.dataset.revealTarget);
    if (panel) {
      panel.hidden = false;
      button.setAttribute("aria-expanded", "true");
    }
  }

  let anchorID = task?.id;
  let edge = "top";
  let target = taskRect?.top || 0;
  if (task && !nextMain.querySelector("#" + task.id)) {
    const articles = Array.from(currentMain.querySelectorAll("article.task[id]"));
    const index = articles.indexOf(task);
    const next = articles.slice(index + 1).find((article) => nextMain.querySelector("#" + article.id));
    const previous = articles.slice(0, index).reverse().find((article) => nextMain.querySelector("#" + article.id));
    if (next) {
      anchorID = next.id;
    } else if (previous) {
      anchorID = previous.id;
      edge = "bottom";
      target = taskRect.bottom;
    } else {
      anchorID = "";
    }
  }

  const previousScrollAnchoring = document.documentElement.style.overflowAnchor;
  document.documentElement.style.overflowAnchor = "none";
  document.body.style.minHeight = Math.ceil(oldScroll + window.innerHeight) + "px";
  currentMain.replaceWith(nextMain);
  formatLocalTimestamps(nextMain);
  fitTaskTitles(nextMain);
  window.scrollTo(0, oldScroll);

  const anchor = anchorID ? document.getElementById(anchorID) : nextMain.querySelector(".empty");
  if (anchor && taskRect) {
    const rect = anchor.getBoundingClientRect();
    const position = edge === "bottom" ? rect.bottom : rect.top;
    const desiredScroll = Math.max(0, oldScroll + position - target);
    document.body.style.minHeight = Math.ceil(Math.max(oldScroll, desiredScroll) + window.innerHeight) + "px";
    window.scrollTo(0, desiredScroll);
  }
  requestAnimationFrame(() => { document.documentElement.style.overflowAnchor = previousScrollAnchoring; });
}

async function updateTask(form) {
  taskUpdatePending = true;
  const task = form.closest("article.task");
  const button = form.querySelector('button[type="submit"]');
  const message = updateMessage(form);
  if (button) button.disabled = true;
  try {
    const response = await fetch(form.action, {
      method: "POST",
      body: new URLSearchParams(new FormData(form)),
      credentials: "same-origin",
      cache: "no-store",
    });
    if (!response.headers.get("Content-Type")?.includes("text/html")) {
      throw new Error("The server did not return a task page.");
    }
    const page = new DOMParser().parseFromString(await response.text(), "text/html");
    const nextMain = page.querySelector("main");
    if (!nextMain) throw new Error("The updated task page is incomplete.");
    replaceTaskView(nextMain, task);
    if (response.ok) {
      const nextURL = new URL(response.url);
      const hash = /^#task-[0-9]+$/.test(window.location.hash) &&
        document.getElementById(window.location.hash.slice(1)) ? window.location.hash : "";
      window.history.replaceState(null, "", nextURL.pathname + nextURL.search + hash);
      const returnTo = document.querySelector('.agent-settings input[name="return_to"]');
      if (returnTo) returnTo.value = window.location.pathname + window.location.search;
      showUpdateMessage(message);
    } else {
      showUpdateMessage(page.querySelector(".error")?.textContent.trim() || "Could not update the task.", true);
    }
  } catch (error) {
    showUpdateMessage("Could not update the task. Try again.", true);
  } finally {
    taskUpdatePending = false;
    if (button && document.contains(button)) button.disabled = false;
  }
}

window.addEventListener("scroll", () => {
  if (window.scrollY === 0) document.body.style.minHeight = "";
}, { passive: true });

function revealHashTask() {
  const hash = window.location.hash;
  if (!/^#task-[0-9]+$/.test(hash)) return;
  const task = document.getElementById(hash.slice(1));
  if (!task) return;
  openParentTasks(task);
  requestAnimationFrame(() => task.scrollIntoView({ block: "start" }));
}

document.addEventListener("click", (event) => {
  if (!(event.target instanceof Element)) return;

  const button = event.target.closest("button[data-reveal-target]");
  if (button) {
    const panel = document.getElementById(button.dataset.revealTarget);
    if (!panel) return;
    const expanded = button.getAttribute("aria-expanded") === "true";
    panel.hidden = expanded;
    button.setAttribute("aria-expanded", String(!expanded));
    if (!expanded) panel.querySelector("input:not([type=hidden])")?.focus();
    return;
  }

  const link = event.target.closest('a[href^="#task-"]');
  if (link) {
    const task = document.getElementById(link.hash.slice(1));
    if (task) openParentTasks(task);
  }
});

window.addEventListener("hashchange", revealHashTask);
revealHashTask();
