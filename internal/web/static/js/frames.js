import { state, cellsOf, frameCells } from "./state.js";
import { send, fetchFrames } from "./api.js";
import { draw, fillPixels } from "./canvas.js";
import { showStatus } from "./status.js";
import { t } from "./i18n.js";

const strip = document.getElementById("frameStrip");
const playBtn = document.getElementById("framePlay");
const onionBtn = document.getElementById("onion");
const fpsField = document.getElementById("fps");

let timer = 0;
let thumbs = [];   // one small canvas per frame
let touched = 0;

function paintThumb(i) {
  const cells = frameCells(i);
  const cv = thumbs[i];
  if (!cells || !cv || cells.length !== state.w * state.h) return;
  if (cv.width !== state.w || cv.height !== state.h) {
    cv.width = state.w;
    cv.height = state.h;
  }
  const ctx = cv.getContext("2d");
  const image = ctx.createImageData(state.w, state.h);
  fillPixels(new Uint32Array(image.data.buffer), cells, null, state.w, state.h, state.palette);
  ctx.putImageData(image, 0, 0);
}

function renderStrip() {
  thumbs = [];
  strip.replaceChildren(...state.frames.map((_, i) => {
    const b = document.createElement("button");
    const cv = document.createElement("canvas");
    const current = i === state.frameCur;
    b.className = "frame-thumb" + (current ? " current" : "");
    b.title = t("frames.thumb", { n: i + 1 });
    b.setAttribute("aria-label", b.title);
    b.setAttribute("aria-pressed", current);
    b.append(cv, document.createTextNode(String(i + 1)));
    b.onclick = () => { stop(); send(`frame go ${i + 1}`); };
    thumbs.push(cv);
    return b;
  }));
  thumbs.forEach((_, i) => paintThumb(i));
  strip.querySelector(".current")?.scrollIntoView({ block: "nearest", inline: "nearest" });
  document.getElementById("frameDel").disabled = state.frames.length < 2;
  playBtn.disabled = state.frames.length < 2;
}

// The server says only how many frames there are; the frames themselves are fetched.
export async function showFrames(m) {
  state.frameCur = m.current - 1;
  state.fps = m.fps;
  if (document.activeElement !== fpsField) fpsField.value = m.fps;
  if (timer) play();
  try {
    const film = await fetchFrames();
    state.frames = film.frames.map((grid) => cellsOf(film.w, film.h, grid));
    state.frameCur = film.current - 1;
  } catch (e) {
    showStatus(e.message, "orange");
    return;
  }
  renderStrip();
  draw();
}

// The frame being drawn on changed; its thumbnail follows at most once per animation frame.
export function touchFrame() {
  touched ||= requestAnimationFrame(() => { touched = 0; paintThumb(state.frameCur); });
}

export function repaintFrames() {
  thumbs.forEach((_, i) => paintThumb(i));
}

function showPlaying() {
  const on = timer !== 0;
  playBtn.textContent = t(on ? "frames.stop" : "frames.play");
  playBtn.setAttribute("aria-pressed", on);
}

function stop() {
  clearInterval(timer);
  timer = 0;
  state.playing = -1;
  showPlaying();
  draw();
}

function play() {
  clearInterval(timer);
  if (state.playing < 0) state.playing = 0;
  timer = setInterval(() => {
    state.playing = (state.playing + 1) % Math.max(1, state.frames.length);
    draw();
  }, 1000 / state.fps);
  showPlaying();
  draw();
}

export function initFrames() {
  playBtn.onclick = () => (timer ? stop() : play());
  document.getElementById("frameAdd").onclick = () => { stop(); send("frame add"); };
  document.getElementById("frameDup").onclick = () => { stop(); send("frame dup"); };
  document.getElementById("frameDel").onclick = () => {
    if (confirm(t("frames.del.confirm", { n: state.frameCur + 1 }))) { stop(); send("frame del"); }
  };
  onionBtn.onclick = () => {
    state.onion = !state.onion;
    onionBtn.setAttribute("aria-pressed", state.onion);
    draw();
  };
  fpsField.onchange = () => {
    const n = Math.max(1, Math.min(30, Math.round(Number(fpsField.value)) || state.fps));
    fpsField.value = n;
    send("fps " + n);
  };
  showPlaying();
}

export { showPlaying as relabelFrames };
