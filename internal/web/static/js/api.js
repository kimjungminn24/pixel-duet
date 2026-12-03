import { showStatus } from "./status.js";
import { t } from "./i18n.js";

// Keeps one stroke command under the server's 4 KB body limit.
const STROKE_CHUNK = 400;

// Commands waiting their turn: {line} or {color, pts} for a stroke.
const pending = [];
let busy = false;
let handlers = {};

async function post(line) {
  const res = await fetch("/cmd", { method: "POST", body: line });
  const text = await res.text();
  if (!res.ok || text.startsWith("err ")) throw new Error(text || t("cmd.badReply"));
}

// The page paints before the server answers, so a refused command leaves it wrong until it reloads the canvas.
async function resync() {
  const res = await fetch("/snapshot");
  if (res.ok) handlers.state?.(await res.json());
}

// One request at a time, so commands reach the hub in order.
async function pump() {
  if (busy) return;
  busy = true;
  while (pending.length) {
    const job = pending.shift();
    const line = job.line ?? `stroke ${job.color} ${job.pts.map(([x, y]) => x + "," + y).join(" ")}`;
    try {
      await post(line);
    } catch (err) {
      showStatus(t("cmd.failed", { message: err.message }), "orange");
      await resync().catch(() => {});
    }
  }
  busy = false;
}

export function send(line) {
  pending.push({ line });
  pump();
}

// Points join the stroke still waiting behind the request in flight, so a fast drag costs few requests.
export function sendStroke(color, pts) {
  for (const p of pts) {
    let tail = pending.at(-1);
    if (!tail?.pts || tail.color !== color || tail.pts.length >= STROKE_CHUNK) {
      tail = { color, pts: [] };
      pending.push(tail);
    }
    tail.pts.push(p);
  }
  pump();
}

export function connect(on) {
  handlers = on;
  const es = new EventSource("/events");
  es.onmessage = (ev) => {
    const m = JSON.parse(ev.data);
    handlers[m.type]?.(m);
  };
  es.onopen = handlers.open;
  es.onerror = handlers.error;
  return es;
}

export async function fetchFrames() {
  const res = await fetch("/frames");
  if (!res.ok) throw new Error(await res.text());
  return res.json();
}

export async function galleryPath() {
  const res = await fetch("/gallery");
  if (!res.ok) throw new Error(t("gallery.failed"));
  return res.text();
}

export async function saveToGallery(name) {
  const res = await fetch("/save", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name, folder: "" }),
  });
  const text = await res.text();
  if (!res.ok) throw new Error(text);
  return text;
}
